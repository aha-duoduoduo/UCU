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
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path == "/slow" {
			w.(http.Flusher).Flush()
			time.Sleep(400 * time.Millisecond)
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
		time.Sleep(1500 * time.Millisecond) // stopped or busy by now: Chrome puts off timers of tabs that do not show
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
