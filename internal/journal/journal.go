// Package journal keeps the action log: one JSON line per tool call, so the user can see
// afterwards what each agent did. Typed text and written values are recorded only as
// their length, and page addresses without their query, since they may hold secrets.
package journal

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"ucu/internal/platform"
)

// Entry is one tool call.
type Entry struct {
	Time    time.Time      `json:"time"`
	Session string         `json:"session"`
	Client  string         `json:"client"`
	Tool    string         `json:"tool"`
	Args    map[string]any `json:"args,omitempty"`
	OK      bool           `json:"ok"`
	Summary string         `json:"summary"` // what happened, and the verdict when there is one
	Millis  int64          `json:"ms"`
}

// Journal appends entries to a file, starting a new file past maxSize (the previous
// one is kept as .1).
type Journal struct {
	mu   sync.Mutex
	path string
}

const maxSize = 4 << 20

func Open(path string) *Journal { return &Journal{path: path} }

// Add records a call. Logging never fails a call; errors are ignored.
func (j *Journal) Add(e Entry) {
	if j == nil {
		return
	}
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if info, err := os.Stat(j.path); err == nil && info.Size() > maxSize {
		_ = os.Rename(j.path, j.path+".1")
	}
	f, err := os.OpenFile(j.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

// Redact sees the original request even when a tool rejects it. An unrecognized
// argument or a value of the wrong type can still be the text meant for a field.
func Redact(raw json.RawMessage) map[string]any {
	var args map[string]any
	if json.Unmarshal(raw, &args) != nil {
		return nil
	}
	redact(args)
	return args
}

func redact(args map[string]any) {
	for k, v := range args {
		args[k] = loggedArg(strings.ToLower(k), v)
	}
}

func loggedArg(name string, value any) any {
	switch v := value.(type) {
	case string:
		switch name {
		case "key":
			return Keys(v)
		case "url", "site":
			return cleanURL(v)
		case "element", "from_element", "to_element", "tab_id", "scope", "limit", "max_chars":
			if _, err := strconv.Atoi(v); err == nil {
				return v
			}
		case "app", "window", "to_app", "to_window", "browser", "tab", "tool", "action", "direction",
			"role", "path", "mode", "button", "modifiers", "want", "screenshot_format":
			return cleanAddresses(v)
		}
		return typedChars(len([]rune(v)))
	case float64:
		switch name {
		case "element", "from_element", "to_element", "tab_id", "tab", "display", "to_display", "scope", "id", "ref", "nth",
			"x", "y", "from_x", "from_y", "to_x", "to_y", "dx", "dy", "width", "height",
			"amount", "pages", "count", "hold", "seconds", "limit", "max_chars", "timeout", "screenshot_quality":
			return v
		}
	case bool:
		switch name {
		case "screenshot", "ocr", "overview", "annotate", "allow_focus_change", "foreground", "jitter",
			"active", "new_tab", "full", "force", "submit", "gone", "any", "all", "read", "quick":
			return v
		}
	case []any:
		if name == "zoom" && len(v) == 4 {
			for _, coord := range v {
				if _, ok := coord.(float64); !ok {
					return "<omitted>"
				}
			}
			return v
		}
		if name != "steps" {
			return fmt.Sprintf("<%d items>", len(v))
		}
		for i, step := range v {
			if fields, ok := step.(map[string]any); ok {
				redact(fields)
			} else {
				v[i] = "<omitted>"
			}
		}
		return v
	case map[string]any:
		if name == "args" || name == "aim" {
			redact(v)
			return v
		}
	case nil:
		return nil
	}
	return "<omitted>"
}

// Keys is a sequence of keys without the characters it types, as a password may be sent one key
// at a time, or all of it as if it were one. Only keys known by name and shortcuts stay: they
// tell what was done.
func Keys(spec string) string {
	var out []string
	typed := 0
	put := func() {
		if typed > 0 {
			out = append(out, typedChars(typed))
			typed = 0
		}
	}
	for _, k := range strings.Fields(spec) {
		if n := typedBy(k); n > 0 {
			typed += n
			continue
		}
		put()
		out = append(out, k)
	}
	put()
	return strings.Join(out, " ")
}

var modifiers = map[string]bool{"cmd": true, "command": true, "super": true, "meta": true, "ctrl": true, "control": true,
	"alt": true, "option": true, "opt": true, "shift": true, "fn": true}

// tellsKey is whether a key is a named one or a shortcut, rather than a character.
func tellsKey(k string) bool {
	name, shortcut := k, false
	for {
		m, rest, ok := strings.Cut(name, "+")
		if !ok || rest == "" || m == "" {
			break
		}
		m = strings.ToLower(m)
		if !modifiers[m] {
			return false
		}
		// With Option alone a Mac types another character.
		typing := m == "shift" || m == "fn" || runtime.GOOS == "darwin" && (m == "alt" || m == "option" || m == "opt")
		name, shortcut = rest, shortcut || !typing
	}
	if _, ok := platform.NamedKeys[strings.ToLower(name)]; ok {
		return true
	}
	return shortcut && len([]rune(name)) == 1
}

// cleanURL drops what may hold a secret from an address: its query, fragment and user.
// Of one that does not parse only the host is left.
func cleanURL(s string) string {
	scheme := addressStart.FindString(s)
	rest := s[len(scheme):]
	upTo := func(s, ends string) string {
		if i := strings.IndexAny(s, ends); i >= 0 {
			return s[:i]
		}
		return s
	}
	host, path := upTo(rest, "/?#"), upTo(rest, "?#")
	if at := strings.LastIndex(host, "@"); at >= 0 {
		path = path[at+1:]
	} else if passwordStart.MatchString(host) {
		maybePort := port.MatchString(host)
		if at := strings.LastIndex(path, "@"); at > 0 && (!maybePort || path[at-1] != '/') {
			path = path[at+1:]
		} else if at := strings.LastIndex(rest, "@"); at >= 0 && !maybePort {
			// The password has the ? or # in it, or the @ is a query's: only a host is safe.
			path = upTo(rest[at+1:], "/?#&=;")
		}
	}
	if u, err := url.Parse(scheme + path); err == nil {
		return u.String()
	}
	if u, err := url.Parse("//" + path); err == nil && scheme == "" { // host:port/path
		return strings.TrimPrefix(u.String(), "//")
	}
	return scheme + upTo(path, "/")
}

var addressStart = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9+.-]*:)?//`)

// passwordStart is a host part that, with an @ after it, is a user and the start of a password
// written with a slash, question mark or number sign in it. One that reads as a host and port
// may be either, and is taken for a password: better a part of a path missing from the log.
// Only this computer, a numeric address and a path part that begins with @ are not.
var (
	passwordStart = regexp.MustCompile(`^[^\[:]+:.*[^0-9]|^([^\[:]*[^\[:0-9.][^\[:]*):`)
	port          = regexp.MustCompile(`:[0-9]*$`)
)

// A tab name may be an address without a scheme or a title with punctuation.
// Quotes can occur within an address, so a space ends it.
var addresses = regexp.MustCompile(`[^\s@:"'<>]*:[^\s@]+@\S+|([a-zA-Z][a-zA-Z0-9+.-]*:)?//\S+` +
	`|(?:[\pL\pN._-]+\.[\pL\pN_-]+|(?i:localhost)|\[[\da-fA-F:.]+\])(?::\d+)?(?:/[^\s?#]*)?[?#]\S+` +
	`|[\pL\pN_-]+(?::\d+|/)[^\s?#]*[?#]\S+|[^\s?#]*[?#][^\s#]*=\S*`)

func cleanAddresses(s string) string {
	if !strings.ContainsAny(s, "?#@") {
		return s
	}
	return addresses.ReplaceAllStringFunc(s, func(a string) string {
		if !strings.ContainsAny(a, "?#@") {
			return a
		}
		return cleanURL(a)
	})
}

// Summarize fits a result's gist (what the call did and its verdict, in one line) to the
// log: addresses without their query, at most 300 characters.
func Summarize(gist string) string {
	out := cleanAddresses(gist)
	if r := []rune(out); len(r) > 300 {
		out = string(r[:300]) + "…"
	}
	return out
}

// Reader reads a journal from where it stopped last time, so following it sees every
// call once, in the order calls finished (a long call is written after shorter ones that
// started later). It finishes the previous file when the journal was rotated.
type Reader struct {
	path   string
	file   os.FileInfo // the file offset is in
	offset int64
}

func NewReader(path string) *Reader { return &Reader{path: path} }

// Read returns the entries added since the last Read: the whole journal the first time.
func (r *Reader) Read() ([]Entry, error) {
	info, err := os.Stat(r.path)
	if err != nil {
		return nil, err
	}
	var out []Entry
	if r.file != nil && !os.SameFile(info, r.file) {
		if old, err := os.Stat(r.path + ".1"); err == nil && os.SameFile(old, r.file) {
			out, _, _ = readFrom(r.path+".1", r.offset)
		}
		r.offset = 0
	}
	r.file = info
	entries, end, err := readFrom(r.path, r.offset)
	r.offset = end
	return append(out, entries...), err
}

// readFrom reads the complete lines from offset on; a line still being written is left
// for the next read.
func readFrom(path string, offset int64) ([]Entry, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, offset, err
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, offset, err
	}
	var out []Entry
	br := bufio.NewReaderSize(f, 1<<16)
	for {
		line, err := br.ReadBytes('\n')
		if err != nil { // EOF, with or without a partial line
			return out, offset, nil
		}
		offset += int64(len(line))
		var e Entry
		if json.Unmarshal(line, &e) == nil {
			out = append(out, e)
		}
	}
}

// Format renders an entry as one line for `ucu log`.
func Format(e Entry) string {
	mark := "✓"
	if !e.OK {
		mark = "✗"
	}
	var args []string
	for _, k := range []string{"app", "window", "element", "x", "y", "key", "path", "url", "text", "value", "action", "direction", "message"} {
		if v, ok := e.Args[k]; ok {
			args = append(args, fmt.Sprintf("%s=%v", k, v))
		}
	}
	return fmt.Sprintf("%s %-12s %-16s %s  %s %s (%d ms)", e.Time.Local().Format("01-02 15:04:05"),
		e.Client, e.Tool, strings.Join(args, " "), mark, e.Summary, e.Millis)
}
