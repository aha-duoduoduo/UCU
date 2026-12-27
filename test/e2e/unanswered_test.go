//go:build e2e

package e2e

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A page with embedded documents that never answer the extension is read and worked in all the
// same, and says which part is missing. Reading one waited out all of the 45 s (2026-12-23), on a site
// built with the wujie framework: it keeps hidden documents whose loading it stops as it begins.
// Headless: nothing here takes focus.
func TestEmbeddedPagesThatDoNotAnswer(t *testing.T) {
	// Stopped before the first byte of its text: Chrome runs no injected function in it.
	const stopped = `<iframe id="shell" style="display:none"></iframe><script>{
		const shell = document.getElementById("shell"), before = shell.contentWindow.document;
		shell.src = "/slow";
		const look = () => { const now = shell.contentWindow.document; if (!now || now === before) setTimeout(look, 1); else shell.contentWindow.stop(); };
		look();
	}</script>`
	pages := map[string]string{
		"/inner":  `<title>Inner</title><button onclick="this.textContent = 'Inner done'">Inner button</button>`,
		"/busy":   `<title>Busy</title><p>Busy text</p><script>setTimeout(() => { for (;;); }, 100)</script>`,
		"/hidden": `<title>Hidden shell</title><button onclick="this.textContent = 'Done'">Outer button</button><div id="host"></div>` + stopped + `<script>host.attachShadow({ mode: "open" }).innerHTML = '<iframe title="Other" src="OTHER/inner"></iframe>'</script>`,
		"/ad":     `<title>Busy frame</title><p>Outer text</p><iframe title="Ad" src="OTHER/busy"></iframe>`,
	}
	var other string
	stops := make(chan bool, 1) // whether the browser gave the hidden document up before it had its text
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path == "/slow" {
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				stops <- true
			case <-time.After(10 * time.Second):
				stops <- false
			}
			return
		}
		fmt.Fprint(w, "<!doctype html>"+strings.ReplaceAll(pages[r.URL.Path], "OTHER", other))
	}))
	t.Cleanup(server.Close)
	other = strings.Replace(server.URL, "127.0.0.1", "localhost", 1) // another site, in a process of its own

	linkExtension(t, "unanswered-profile", "--headless=new")
	read := func(path string, atMost time.Duration) (tab int, page string) {
		t.Helper()
		page = call(t, "browser_open", map[string]any{"url": server.URL + path, "new_tab": true})
		if _, err := fmt.Sscanf(page[strings.Index(page, "Tab "):], "Tab %d:", &tab); err != nil {
			t.Fatalf("no tab in:\n%s", page)
		}
		if path == "/hidden" && !<-stops {
			t.Fatal("not set up: the page did not stop its hidden document while that loaded")
		}
		time.Sleep(1500 * time.Millisecond) // busy by now: Chrome puts off timers of tabs that do not show
		start := time.Now()
		page = call(t, "browser_read", map[string]any{"tab_id": tab})
		if took := time.Since(start); took > atMost {
			t.Errorf("reading %s took %v:\n%s", path, took, page)
		}
		return tab, page
	}

	// Hidden ones are not waited for, and an embedded page in a shadow tree beside them is read.
	tab, page := read("/hidden", 2*time.Second)
	if strings.Contains(page, "not read") {
		t.Errorf("a hidden document is nothing to tell of:\n%s", page)
	}
	for _, name := range []string{"Outer button", "Inner button"} {
		start := time.Now()
		call(t, "browser_click", map[string]any{"tab_id": tab, "element": webElement(t, page, "button", name)})
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("clicking %q took %v", name, took)
		}
	}
	if page = call(t, "browser_find", map[string]any{"tab_id": tab, "text": "done"}); !strings.Contains(page, `"Done"`) || !strings.Contains(page, `"Inner done"`) {
		t.Errorf("both clicks reached their buttons:\n%s", page)
	}

	// One that shows is given a while, once, and the rest of the page comes without it.
	tab, page = read("/ad", 8*time.Second)
	if !strings.Contains(page, "Outer text") || !strings.Contains(page, `embedded page "Ad"`) || !strings.Contains(page, "does not answer") {
		t.Errorf("the page is read, and what does not answer is named:\n%s", page)
	}
	start := time.Now()
	page = call(t, "browser_find", map[string]any{"tab_id": tab, "text": "Outer"})
	if took := time.Since(start); took > 2*time.Second || !strings.Contains(page, "were not searched") {
		t.Errorf("it is not waited for again (%v), and a search says what it left out:\n%s", took, page)
	}
}

// A click and a text sent in a page that never finishes loading take effect and are told at
// once. What looks at a dialog afterwards waited for the load, until the 45 s ran out, and the
// agent was told that nobody knows whether it was sent. Headless: nothing here takes focus.
func TestActingWhileThePageLoads(t *testing.T) {
	quit := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!doctype html><title>Loads on</title><p id="said">Nothing yet</p>
			<button onclick="ask.showModal()">Ask</button>
			<dialog id="ask"><form method="dialog"><label>Name <input id="name"></label><button value="ok" onclick="said.textContent = 'Clicked'">Agree</button></form></dialog>
			<script>ask.querySelector("form").addEventListener("submit", () => { if (name1()) said.textContent = "Sent " + name1(); }); function name1() { return document.getElementById("name").value; }</script>`)
		w.(http.Flusher).Flush() // and the rest of its text never comes
		select {
		case <-quit:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(quit) })

	linkExtension(t, "loading-profile", "--headless=new")
	page := call(t, "browser_open", map[string]any{"url": server.URL + "/", "new_tab": true})
	tab := openedTab(t, page)
	soon := func(tool string, args map[string]any) string {
		t.Helper()
		args["tab_id"] = tab
		start := time.Now()
		out := call(t, tool, args)
		took := time.Since(start)
		t.Logf("%s took %v", tool, took.Round(100*time.Millisecond))
		if took > 15*time.Second {
			t.Errorf("%s took %v:\n%s", tool, took, out)
		}
		return out
	}
	page = soon("browser_read", map[string]any{"full": true})
	page = soon("browser_click", map[string]any{"element": webElement(t, page, "button", "Ask")})
	page = soon("browser_click", map[string]any{"element": webElement(t, page, "button", "Agree")})
	page = soon("browser_read", map[string]any{"full": true})
	if !strings.Contains(page, "Clicked") {
		t.Errorf("the click took effect:\n%s", page)
	}
	soon("browser_click", map[string]any{"element": webElement(t, page, "button", "Ask")})
	page = soon("browser_read", map[string]any{"full": true})
	soon("browser_type", map[string]any{"element": webElement(t, page, "textfield", "Name"), "text": "Ada", "submit": true})
	if page = soon("browser_read", map[string]any{"full": true}); !strings.Contains(page, "Sent Ada") {
		t.Errorf("the text was sent:\n%s", page)
	}
}
