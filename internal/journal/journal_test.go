package journal

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRedactReachesBatchSteps(t *testing.T) {
	args := Redact(json.RawMessage(`{"steps":[
		{"tool":"type_text","args":{"app":"Notes","text":"hunter2"}},
		{"tool":"open_url","args":{"url":"https://me:pw@example.com/a?token=s3cret#x"}},
		{"tool":"browser_navigate","args":{"url":"127.0.0.1:8080/cb?code=s3cret"}}]}`))
	b, _ := json.Marshal(args)
	for _, secret := range []string{"hunter2", "s3cret", "pw@"} {
		if strings.Contains(string(b), secret) {
			t.Errorf("%q left in %s", secret, b)
		}
	}
	if !strings.Contains(string(b), `"app":"Notes"`) || !strings.Contains(string(b), "example.com/a") {
		t.Errorf("where the agent acted is gone: %s", b)
	}
}

// A password in an address must not reach the log however the address is written.
func TestCleanURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://me:s3cret@example.com/a%zz/b":   "https://example.com",
		"https://me:s3%cret@example.com/a?x=1":   "https://example.com/a",
		"me:s3/cret@example.com/a":               "example.com/a",
		"https://me:s3/cr?e#t@example.com/a":     "https://example.com/a",
		"//me:s3cret@example.com/a":              "//example.com/a",
		"https://me:123/s3cret@example.com/a":    "https://example.com/a",
		"me:pw@example.com:8080/a#x":             "example.com:8080/a",
		"127.0.0.1:8080/users/%zz?x=1":           "127.0.0.1:8080",
		"127.0.0.1:8080/cb?code=1":               "127.0.0.1:8080/cb",
		"http://localhost:3000/@vite/client?t=1": "http://localhost:3000/@vite/client",
		"https://example.com/@someone/post":      "https://example.com/@someone/post",
		"http://[::1]/a@b":                       "http://[::1]/a@b",
		"about:blank":                            "about:blank",
		"file:///a/b@2x.png":                     "file:///a/b@2x.png",
	} {
		if got := cleanURL(in); got != want {
			t.Errorf("cleanURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSummarizeDropsQueries(t *testing.T) {
	s := Summarize("Tab 3: \"Inbox\" — https://mail.example.com/u/0/?token=s3cret#inbox Result: read")
	if strings.Contains(s, "s3cret") || !strings.Contains(s, "https://mail.example.com/u/0/") || !strings.HasSuffix(s, "Result: read") {
		t.Errorf("summary %q", s)
	}
	if s := Summarize("Opened https://me:pw'cret@example.com/a in Chrome."); s != "Opened https://example.com/a in Chrome." {
		t.Errorf("summary %q", s)
	}
}

// A long call is written after shorter ones that started later; following the journal
// still shows it, and a rotation loses nothing.
func TestReaderFollowsAppendsAndRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "actions.jsonl")
	j := Open(path)
	t0 := time.Now()
	j.Add(Entry{Time: t0, Tool: "first"})
	r := NewReader(path)
	if got := tools(t, r); got != "first" {
		t.Fatalf("first read %q", got)
	}
	j.Add(Entry{Time: t0.Add(2 * time.Second), Tool: "short"})
	j.Add(Entry{Time: t0.Add(time.Second), Tool: "long"}) // started earlier, finished later
	if got := tools(t, r); got != "short long" {
		t.Fatalf("after appends %q", got)
	}
	j.Add(Entry{Time: t0, Tool: "before-rotation"})
	if err := os.Rename(path, path+".1"); err != nil {
		t.Fatal(err)
	}
	j.Add(Entry{Time: t0, Tool: "after-rotation"})
	if got := tools(t, r); got != "before-rotation after-rotation" {
		t.Fatalf("across the rotation %q", got)
	}
	f, _ := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	_, _ = f.WriteString(`{"tool":"half`) // a line still being written
	f.Close()
	if got := tools(t, r); got != "" {
		t.Fatalf("a partial line was read: %q", got)
	}
}

func tools(t *testing.T, r *Reader) string {
	t.Helper()
	entries, err := r.Read()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Tool)
	}
	return strings.Join(names, " ")
}

func TestNoTypedKeysInBatchLog(t *testing.T) {
	a := Redact(json.RawMessage(`{"steps":[{"args":{"key":"1 2 3 4"}}]}`))
	b, _ := json.Marshal(a)
	if strings.Contains(string(b), "1 2 3 4") {
		t.Fatal("key sequence in log")
	}
	if got := Keys("cmd+a Delete 1 shift+A Return"); got != "cmd+a Delete <2 characters> Return" {
		t.Errorf("%q", got)
	}
}

func TestAddressWithoutScheme(t *testing.T) {
	b, _ := json.Marshal(Redact(json.RawMessage(`{"url":"user:secret@example.com/page?q=private"}`)))
	if strings.Contains(string(b), "secret") || !strings.Contains(string(b), "example.com/page") {
		t.Error(string(b))
	}
}
