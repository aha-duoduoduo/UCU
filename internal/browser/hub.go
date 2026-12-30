// Package browser connects the daemon to the UCU Chrome extension.
//
// Chrome starts `ucu` as a native messaging host for the extension; the host relays
// between Chrome and the daemon's socket (host.go). On the daemon's side a Hub holds
// those links and sends the extension tab commands (commands.go):
//
//	daemon → extension: {"id":"q7k2-1","command":"snapshot","args":{...}}
//	extension → daemon: {"id":"q7k2-1","ok":true,"result":{...}}  or  {"id":"q7k2-1","ok":false,"code":"...","error":"..."}
package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"ucu/internal/fileutil"
	"ucu/internal/identity"
)

var (
	// HostName is the native messaging host the extension connects to.
	HostName = identity.BrowserHost
	// ExtensionID follows from the extension's key.
	ExtensionID = identity.ExtensionID
)

// callTimeout bounds a whole call: waiting to send, sending and the reply.
var callTimeout = 45 * time.Second

// linkWait is how long an extension may take to link after the daemon or the browser has
// started, or the link before has ended: the host needs up to 1.5 s to find a new daemon.
var linkWait = 3 * time.Second

// Error is a failure reported by the extension, or the lack of one to ask.
type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

// Code returns the extension's error code of err, or "".
func Code(err error) string {
	var be *Error
	if errors.As(err, &be) {
		return be.Code
	}
	return ""
}

// errNoExtension tells an agent how to install the extension, with the folder itself: one
// was told of a command that prints it, which its sandbox stopped, as it writes files too,
// and then turned Developer mode off again after each install, which stops the extension
// (Codex on Windows, 2026-12-12).
func (h *Hub) errNoExtension() *Error {
	return &Error{Code: "no_extension", Message: fmt.Sprintf("the UCU browser extension is not connected: "+
		"%s must be running with it installed. If installed, enable Developer mode on the extensions page, switch UCU on and reload UCU. If missing and the user wants it, you can install it with these tools: open %s "+
		"(open_url with app and new_tab=true), turn on %s, click Load unpacked and give the folder %s "+
		"in the chooser. Leave Developer mode on: the extension stops without it"+browserWithoutExtension, browsers, extensionsPage, developerMode, h.Folder)}
}

type request struct {
	ID      string `json:"id"`
	Command string `json:"command"`
	Args    any    `json:"args"`
}

type reply struct {
	ID     string          `json:"id"`
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result"`
	Code   string          `json:"code"`
	Error  string          `json:"error"`
}

type link struct {
	since   time.Time
	pid     int    // the browser process, 0 when the host did not say
	token   string // starts the ids of the link's commands: a late reply to another link's command matches none
	wmu     sync.Mutex
	w       io.Writer
	mu      sync.Mutex
	next    int
	pending map[string]chan reply
	closed  bool // the link ended; nothing more is sent on it

	who   string        // the browser profile at the other end, set once named is closed
	app   string        // what its browser is called, and which of the profiles of one it is, set
	nth   int           // with who (Hub.label)
	user  string        // the name the user gave the profile, "" when not known
	named chan struct{} // closed when who is known

	ready, needsReload bool    // set before named is closed
	front              *string // what Front told it last
}

// send writes one command, giving up at deadline. A link that did not take the whole
// line is closed, since what came after it would not parse.
func (l *link) send(line []byte, deadline time.Time) error {
	l.wmu.Lock()
	defer l.wmu.Unlock()
	if d, ok := l.w.(interface{ SetWriteDeadline(time.Time) error }); ok {
		_ = d.SetWriteDeadline(deadline)
	}
	_, err := l.w.Write(line)
	if c, ok := l.w.(io.Closer); ok && err != nil {
		_ = c.Close()
	}
	return err
}

func (l *link) forget(id string) {
	l.mu.Lock()
	delete(l.pending, id)
	l.mu.Unlock()
}

// Hub holds the extension links: each browser profile with the extension connects once, and
// all of them are used (browsers.go).
type Hub struct {
	build     string
	outdated  func(bool)
	stalePath string
	Name      func(pid int) string      // browser name for a process
	DataDir   func(pid int) string      // the folder of a browser process's profiles
	Running   func(dataDir string) bool // whether the user has a browser with that folder open
	Folder    string                    // where Chrome loads the extension from, set before the hub is used

	mu       sync.Mutex
	links    []*link
	arrived  chan struct{}       // closed when a link attaches, then replaced
	due      time.Time           // until when a call waits for one; later there is no extension
	tabs     map[int]place       // the tabs given out, by the number they were given
	groups   map[groupOf]int     // the tab groups of sessions, as last reported
	stale    map[string]outdated // the last outdated handshake, by profile
	expiry   *time.Timer
	profiles map[string][]string // the profiles seen, by what their browser is called
}

// outdated is a profile whose extension was not of this build when it was last heard of.
type outdated struct {
	Seen    time.Time `json:"seen"`
	DataDir string    `json:"dataDir,omitempty"` // its browser's, "" when that is not known
	Profile string    `json:"profile,omitempty"` // its folder, "" when it was not found
}

// gone reports that the profile, or the extension in it, is no longer there.
func (o outdated) gone() bool {
	if o.Profile != "" {
		return len(extensionData(o.Profile)) == 0
	}
	_, err := os.Stat(o.DataDir)
	return o.DataDir != "" && errors.Is(err, fs.ErrNotExist)
}

// groupOf names a session's tab group in one browser profile.
type groupOf struct{ session, who string }

// place is where a tab is: a browser profile, and the number it has there. Two browsers may
// number theirs alike, and one may go away: what was chosen in one is never looked for in
// another.
type place struct {
	who string
	id  int
}

func NewHub() *Hub {
	return &Hub{arrived: make(chan struct{}), due: time.Now().Add(linkWait), tabs: map[int]place{}, groups: map[groupOf]int{}, profiles: map[string][]string{}}
}

// WatchExtension restores pending reload notices before the first browser connects.
func (h *Hub) WatchExtension(home, build string, notify func(bool)) {
	h.Folder = Folder(home)
	h.build, h.outdated = build, notify
	h.stalePath = filepath.Join(home, "extension-outdated.json")
	var stale map[string]outdated
	data, err := os.ReadFile(h.stalePath)
	if err == nil {
		err = json.Unmarshal(data, &stale)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("read extension status: %v", err)
		_ = os.Remove(h.stalePath)
	}
	if err == nil && len(stale) > 0 {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.stale = stale
		h.refreshNotices(false)
	}
}

// Expect has calls wait for a link again: a browser has just been opened.
func (h *Hub) Expect() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.due = time.Now().Add(linkWait)
}

// Connected reports whether an extension is linked.
func (h *Hub) Connected() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.links) > 0
}

// Serve runs one extension link of browser process pid: replies are read from dec,
// commands written to w. It returns when the connection ends.
func (h *Hub) Serve(dec *json.Decoder, w io.Writer, pid int) {
	l := &link{since: time.Now(), pid: pid, token: strconv.FormatUint(rand.Uint64(), 36), w: w, pending: map[string]chan reply{}, named: make(chan struct{})}
	h.mu.Lock()
	h.links = append(h.links, l)
	close(h.arrived)
	h.arrived = make(chan struct{})
	h.mu.Unlock()
	go l.name(h)

	for {
		var r reply
		if err := dec.Decode(&r); err != nil {
			break
		}
		l.mu.Lock()
		ch := l.pending[r.ID]
		delete(l.pending, r.ID)
		l.mu.Unlock()
		if ch != nil {
			ch <- r
		}
	}

	h.mu.Lock()
	for i, other := range h.links {
		if other == l {
			h.links = append(h.links[:i], h.links[i+1:]...)
			break
		}
	}
	h.due = time.Now().Add(linkWait)
	h.mu.Unlock()
	l.mu.Lock()
	l.closed = true
	for id, ch := range l.pending {
		ch <- reply{ID: id, Code: "no_extension", Error: "the browser extension disconnected"}
	}
	l.pending = nil
	l.mu.Unlock()
}

func (h *Hub) extensionStatus(instance string, stale bool, dataDir string) {
	if h.outdated == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if stale {
		if h.stale == nil {
			h.stale = make(map[string]outdated)
		}
		h.stale[instance] = outdated{Seen: time.Now(), DataDir: dataDir}
	} else {
		before := len(h.stale)
		delete(h.stale, instance)
		delete(h.stale, "") // An extension predating profile IDs can only be identified once updated.
		if before == len(h.stale) {
			return
		}
	}
	h.refreshNotices(true)
}

const (
	noticeLifetime = 7 * 24 * time.Hour
	noticeLook     = time.Minute // how often what the notice depends on is looked at while it is due
)

// refreshNotices has the user told to reload the extension while a browser is open that needs
// it. One that is closed loads the new files as it starts; one that Chrome switched off as it
// reloaded is not heard of again, so a notice outlasts its link. A profile that was deleted, or
// had the extension taken out, needs nothing.
func (h *Hub) refreshNotices(changed bool) {
	if h.expiry != nil {
		h.expiry.Stop()
		h.expiry = nil
	}
	now := time.Now()
	due := false
	for instance, one := range h.stale {
		if one.Profile == "" { // one just made is not written down at first
			if one.Profile, _ = profileOf(one.DataDir, instance); one.Profile != "" {
				h.stale[instance] = one
				changed = true
			}
		}
		if !one.Seen.Add(noticeLifetime).After(now) || one.gone() {
			delete(h.stale, instance)
			changed = true
		} else {
			due = due || one.DataDir == "" || h.Running == nil || h.Running(one.DataDir)
		}
	}
	if len(h.stale) > 0 {
		h.expiry = time.AfterFunc(noticeLook, func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.refreshNotices(false)
		})
	}
	h.outdated(due)
	if !changed {
		return
	}
	var err error
	if len(h.stale) == 0 {
		err = os.Remove(h.stalePath)
	} else {
		data, _ := json.Marshal(h.stale)
		err = fileutil.WriteWhole(h.stalePath, data)
	}
	if err != nil {
		log.Printf("save extension status: %v", err)
	}
}

// name asks the extension which profile it is in: an id it keeps. One from before it did is
// known by its link alone, and is another once it reloads.
func (l *link) name(h *Hub) {
	var r struct {
		Instance string `json:"instance"`
		Build    string `json:"build"`
	}
	c := Calls{hub: h, ctx: context.Background()}
	err := c.send(l, "hello", asks, At{}, map[string]string{"build": h.build}, &r)
	l.ready = err == nil && (h.build == "" || r.Build == h.build)
	l.needsReload = h.build != "" && (Code(err) == "unknown_command" || err == nil && !l.ready)
	var dataDir string
	if h.DataDir != nil {
		dataDir = h.DataDir(l.pid)
		_, l.user = profileOf(dataDir, r.Instance)
	}
	if h.build != "" && (l.needsReload || l.ready) {
		h.extensionStatus(r.Instance, l.needsReload, dataDir)
	}
	l.who = fmt.Sprintf("%s/%d", r.Instance, l.pid)
	if r.Instance == "" {
		l.who = l.token
	}
	l.app, l.nth = h.numbered(l.who, l.pid)
	close(l.named)
}

// find is the link of the browser a tab is in, and the tab's number there.
func (h *Hub) find(ctx context.Context, tab int) (*link, int, error) {
	h.mu.Lock()
	at, ok := h.tabs[tab]
	h.mu.Unlock()
	if ok {
		if l := h.linked(ctx, at.who); l != nil {
			return l, at.id, nil
		}
		if h.Connected() {
			return nil, 0, &Error{Code: "no_browser", Message: fmt.Sprintf("the browser tab %d is in is no longer connected; browser_tabs lists the tabs there are now", tab)}
		}
		return nil, 0, h.errNoExtension()
	}
	l := h.linked(ctx, "")
	if l == nil {
		return nil, 0, h.errNoExtension()
	}
	h.mu.Lock()
	several := len(h.links) > 1
	h.mu.Unlock()
	if several && tab != 0 {
		return nil, 0, &Error{Code: "no_tab", Message: fmt.Sprintf("there is no tab %d known; browser_tabs lists the tabs", tab)}
	}
	return l, tab, nil
}

// give is the number a tab is given out under: its own, unless a tab of another browser has it.
func (h *Hub) give(l *link, id *int) {
	if *id == 0 {
		return
	}
	who := l.profile()
	h.mu.Lock()
	defer h.mu.Unlock()
	for n := *id; ; n += 1_000_000_007 {
		at, taken := h.tabs[n]
		if !taken {
			h.tabs[n] = place{who, *id}
		}
		if !taken || at == (place{who, *id}) {
			*id = n
			return
		}
	}
}

func (h *Hub) giveOpened(l *link, session string, o *Opened) {
	h.give(l, &o.ID)
	h.grouped(l, session, o.GroupID)
}

// grouped notes the group a tab of the session went into, nil when it went into none.
func (h *Hub) grouped(l *link, session string, id *int) {
	if id == nil {
		return
	}
	who := l.profile()
	h.mu.Lock()
	h.groups[groupOf{session, who}] = *id
	h.mu.Unlock()
}

// ownGroup is the session's tab group in the browser of l as last reported, nil when there is
// none: the extension forgets its groups when it reloads.
func (h *Hub) ownGroup(l *link, session string) *int {
	who := l.profile()
	h.mu.Lock()
	defer h.mu.Unlock()
	if id, ok := h.groups[groupOf{session, who}]; ok {
		return &id
	}
	return nil
}

// Calls sends commands for one call of an agent.
type Calls struct {
	hub *Hub
	ctx context.Context // ends when nobody waits for the call any more
	// ready, when set, is asked right before a command that does something goes out, and while
	// it runs: why it must not, or nil.
	ready func(At) error
	// stalled, when set, is asked while a command that runs in a page gets no answer: what it
	// returns, unless nil, ends the wait: an *Error gives the command up, anything else holds
	// it up (Held). It is told the command and how long that has had no answer.
	stalled Stalled
	session string // that of the agent, whose tabs are kept from sleeping (awake.js)
}

// Stalled looks for what keeps a page's command from being answered (Calls).
type Stalled func(at At, command string, waited time.Duration) error

// For is how the call with ctx reaches the browser (see Calls).
func (h *Hub) For(ctx context.Context, ready func(At) error, stalled Stalled) Calls {
	return Calls{hub: h, ctx: ctx, ready: ready, stalled: stalled}
}

// By is c for a session's use of the tabs.
func (c Calls) By(session string) Calls {
	c.session = session
	return c
}

// do sends a command about a tab, or the browser for tab 0, waits for its reply and decodes
// the reply's result into result, which is nil for a command that returns nothing to use.
// extra are the command's arguments beside at. The link is that of the tab's browser.
func (c Calls) do(command string, kind kind, at At, extra, result any) (*link, error) {
	l, id, err := c.hub.find(c.ctx, at.TabID)
	if err != nil {
		return nil, err
	}
	return l, c.sendFor(l, command, kind, at, id, extra, result)
}

func (c Calls) send(l *link, command string, kind kind, at At, extra, result any) error {
	return c.sendFor(l, command, kind, at, at.TabID, extra, result)
}

// ended is why nobody waits for the call any more: it was given up, or its time is over.
func (c Calls) ended() error {
	if errors.Is(c.ctx.Err(), context.DeadlineExceeded) {
		return &Error{Code: "no_answer", Message: "the page did not answer in the time there was for it"}
	}
	return &Error{Code: "stopped", Message: "the call was cancelled"}
}

func (c Calls) sendFor(l *link, command string, kind kind, given At, id int, extra, result any) error {
	session := ""
	if given.group != nil {
		group := *given.group
		session = group.Session
		group.ID = c.hub.ownGroup(l, group.Session)
		extra = withGroup{extra, group}
	}
	acts := kind&acts != 0
	stop := func() error { // why to go no further
		if c.ctx.Err() != nil {
			return c.ended()
		}
		if acts && c.ready != nil {
			return c.ready(given)
		}
		return nil
	}
	deadline := time.Now().Add(callTimeout)
	at := given
	at.TabID, at.By = id, c.session
	args, err := arguments(at, extra)
	if err != nil {
		return err
	}
	if err := stop(); err != nil {
		return err
	}
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return &Error{Code: "no_extension", Message: "the browser extension disconnected"}
	}
	l.next++
	reqID := l.token + "-" + strconv.Itoa(l.next)
	ch := make(chan reply, 1)
	l.pending[reqID] = ch
	l.mu.Unlock()

	line, err := json.Marshal(request{ID: reqID, Command: command, Args: args})
	if err == nil {
		err = l.send(append(line, '\n'), deadline)
	}
	if err != nil {
		l.forget(reqID)
		return &Error{Code: "no_extension", Message: "sending to the browser extension failed: " + err.Error()}
	}
	// An action nobody waits for goes no further in the browser; what it did by then is done.
	cancel := func() {
		l.forget(reqID)
		if !acts {
			return
		}
		line, _ := json.Marshal(request{ID: reqID + "-x", Command: "cancel", Args: map[string]string{"call": reqID}})
		go func() { _ = l.send(append(line, '\n'), time.Now().Add(time.Second)) }()
	}
	giveUp := func(why error) error {
		cancel()
		if !acts {
			return why
		}
		return &Error{Code: "unknown", Message: fmt.Sprintf("%v, after the browser had been told to %s: whether that was still done is not known. Look at the page before doing it again", why, command)}
	}

	sent := time.Now()
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	look := time.NewTicker(stallLook)
	defer look.Stop()
	for {
		select {
		case r := <-ch:
			return r.read(command, result)
		case <-c.ctx.Done():
			return giveUp(stop())
		case <-look.C:
			if err := stop(); err != nil {
				return giveUp(err)
			}
			if c.stalled == nil || kind&inPage == 0 {
				continue
			}
			if why := c.stalled(given, command, time.Since(sent)); why != nil {
				if gone := (*Error)(nil); errors.As(why, &gone) {
					cancel()
					return why
				}
				return &Held{Cause: why, command: command, session: session, reply: ch, hub: c.hub, link: l, forgotten: make(chan struct{}), forget: sync.OnceFunc(cancel)}
			}
		case <-timer.C:
			cancel()
			return &Error{Code: "timeout", Message: fmt.Sprintf("the browser extension did not answer %s in %s", command, callTimeout)}
		}
	}
}

// withGroup are arguments with the group a tab the action opens goes into.
type withGroup struct {
	extra any
	group Group
}

func arguments(at At, extra any) (json.RawMessage, error) {
	if w, ok := extra.(withGroup); ok {
		rest, err := joined(at, w.extra)
		if err != nil {
			return nil, err
		}
		return joined(rest, struct {
			Group Group `json:"group"`
		}{w.group})
	}
	return joined(at, extra)
}

// joined is one JSON object of two, or of one and nil.
func joined(a, b any) (json.RawMessage, error) {
	x, err := json.Marshal(a)
	if err != nil {
		return nil, err
	}
	y, err := json.Marshal(b)
	if err != nil || string(y) == "null" || string(y) == "{}" {
		return x, err
	}
	if string(x) == "{}" {
		return y, nil
	}
	return append(append(x[:len(x)-1], ','), y[1:]...), nil
}

// kind is what a command does, said where it is sent.
type kind int

const (
	acts   kind = 1 << iota // does something in the browser
	inPage                  // waits for the page: a dialog it has open holds the command up

	asks kind = 0 // only asks the extension
)

// stallLook is how often a command without an answer is looked into.
const stallLook = 300 * time.Millisecond

// Held is a command that was sent and waits for something other than the extension: Cause.
// It goes on once that is out of the way, and its answer still comes (Wait).
type Held struct {
	Cause   error
	command string
	session string // whose tabs it opens
	reply   chan reply
	hub     *Hub
	link    *link

	forget    func()
	once      sync.Once
	forgotten chan struct{}
}

func (h *Held) Error() string { return h.Cause.Error() }
func (h *Held) Unwrap() error { return h.Cause }

// Wait reads the command's answer into result; done is
// false when it has not come within d, and may be waited for again.
func (h *Held) Wait(d time.Duration, result *Answer) (done bool, err error) {
	select {
	case <-h.forgotten:
		return true, &Error{Code: "stopped", Message: "it was cancelled meanwhile"}
	case r := <-h.reply:
		err := r.read(h.command, result)
		for i := range result.Opened {
			h.hub.giveOpened(h.link, h.session, &result.Opened[i])
		}
		return true, err
	case <-time.After(d):
		return false, nil
	}
}

// Forget gives the answer up, and has an action go no further once what holds it up is gone.
func (h *Held) Forget() {
	h.once.Do(func() { close(h.forgotten) })
	h.forget()
}

// ForgetWhen forgets the command as soon as over says so while it is held up: the user may
// answer the dialog themselves long after they stopped the agent.
func (h *Held) ForgetWhen(over func() bool) {
	go func() {
		for tick := time.NewTicker(stallLook); ; {
			select {
			case <-h.forgotten:
				tick.Stop()
				return
			case <-tick.C:
				if len(h.reply) > 0 || over() {
					tick.Stop()
					if len(h.reply) == 0 {
						h.Forget()
					}
					return
				}
			}
		}
	}()
}

// read decodes the reply to a command into result, which may be nil.
func (r reply) read(command string, result any) error {
	if !r.OK {
		if r.Code == "unknown_command" {
			return &Error{Code: r.Code, Message: "The connected UCU extension is outdated. Open the browser’s extensions page, enable Developer mode, switch UCU on and reload UCU. If it still shows the old version, load the extension folder shown by ucu extension."}
		}
		if r.Error == "" {
			r.Error = "the browser extension failed"
		}
		return &Error{Code: r.Code, Message: r.Error}
	}
	if result == nil || len(r.Result) == 0 {
		return nil
	}
	if err := json.Unmarshal(r.Result, result); err != nil {
		return fmt.Errorf("the browser extension's answer to %s does not read: %w", command, err)
	}
	return nil
}
