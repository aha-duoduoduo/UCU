package engine

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"ucu/internal/journal"
)

func TestCloseSameTitleAcrossSites(t *testing.T) {
	e := New(withRules(t, `{"allow":["site:https://shop.example","window_titles"],"confirm_risky":false}`))
	e.cursor = false
	sent := fakeExtension(t, e.Browser, func(command string) map[string]any {
		shop := map[string]any{"tabId": 11, "title": "Orders", "url": "https://shop.example/orders", "origin": "https://shop.example", "idle": 20}
		switch command {
		case "tabs":
			return map[string]any{"tabs": []map[string]any{
				{"tabId": 12, "title": "Orders", "url": "https://other.example/private", "origin": "https://other.example", "idle": 1},
				shop,
			}}
		case "close":
			return map[string]any{"closed": true}
		}
		return shop
	})
	for _, r := range []Result{
		e.webClose("s", webCloseArgs{Tab: "Orders"}),
		runProgram(e, `tab("Orders").close()`),
	} {
		if !r.IsError || !strings.Contains(r.Text, `tab 11 "Orders"`) || !strings.Contains(r.Text, `tab 12 "Orders"`) ||
			!strings.Contains(r.Text, "other.example") || strings.Contains(r.Text, "/private") {
			t.Errorf("expected both choices without the unapproved address: %s", r.Text)
		}
	}
	for _, cmd := range sent() {
		if strings.HasPrefix(cmd, "close ") {
			t.Errorf("closed by title alone: %s", cmd)
		}
	}
	tells(t, e.webRead("s", webReadArgs{Tab: "Orders"}), false, "Tab 11:")
	before := len(sent())
	tells(t, runProgram(e, `tab("Orders").close()`), false)
	for _, cmd := range sent()[before:] {
		if strings.HasPrefix(cmd, "close ") && strings.Contains(cmd, `"tabId":11`) {
			return
		}
	}
	t.Errorf("did not close the only tab read: %v", sent()[before:])
}

func TestCloseSameTitleWithoutTitlePermission(t *testing.T) {
	e := New(withRules(t, `{"allow":["site:https://shop.example"],"deny":["window_titles"],"confirm_risky":false}`))
	e.cursor = false
	sent := fakeExtension(t, e.Browser, func(command string) map[string]any {
		shop := map[string]any{"tabId": 11, "title": "Orders", "origin": "https://shop.example", "url": "https://shop.example/orders"}
		switch command {
		case "tabs":
			return map[string]any{"tabs": []map[string]any{
				shop, {"tabId": 12, "title": "Orders", "origin": "https://other.example", "url": "https://other.example/private"},
			}}
		case "close":
			return map[string]any{"closed": true}
		}
		return shop
	})
	r := e.webClose("s", webCloseArgs{Tab: "Orders"})
	if !r.IsError || !strings.Contains(r.Text, "tab_id") || strings.Contains(r.Text, "other.example") || strings.Contains(r.Text, "12") {
		t.Errorf("expected a request for an ID without revealing the other site: %s", r.Text)
	}
	for _, cmd := range sent() {
		if strings.HasPrefix(cmd, "close ") {
			t.Errorf("closed a tab with an unseen namesake: %s", cmd)
		}
	}
	tells(t, e.webRead("s", webReadArgs{Tab: "Orders"}), false, "Tab 11:")
	tells(t, e.webClose("s", webCloseArgs{TabID: 11}), false)
}

func TestTabAddressesInLog(t *testing.T) {
	e := New(nil)
	path := filepath.Join(t.TempDir(), "actions.jsonl")
	e.Journal = journal.Open(path)
	log := journal.NewReader(path)
	const address = "https://shop.example/orders?code=private#details"
	fakeExtension(t, e.Browser, func(command string) map[string]any {
		tab := map[string]any{"tabId": 11, "title": "Orders", "url": address, "origin": "https://shop.example"}
		if command == "tabs" {
			return map[string]any{"tabs": []map[string]any{tab}}
		}
		return tab
	})
	for _, c := range []struct {
		tool, key, name, want string
		missing               bool
	}{
		{"browser_read", "tab", address, "https://shop.example/orders", false},
		{"browser_tabs", "site", "shop.example/orders?code=private", "shop.example/orders", false},
		{"browser_read", "tab", "localhost:3000/callback?code=private", "localhost:3000/callback", true},
		{"browser_read", "tab", "/callback?code=private", "/callback", true},
		{"browser_read", "tab", "callback?code=private", "callback", true},
		{"browser_read", "tab", "/callback#access_token=private", "/callback", true},
		{"browser_read", "tab", "callback#access_token=private", "callback", true},
		{"browser_read", "tab", "other.example/cb#private", "other.example/cb", true},
		{"browser_read", "tab", "Ready? Check #2", "Ready? Check #2", true},
	} {
		args, _ := json.Marshal(map[string]string{c.key: c.name})
		r := e.Call("s", "test", c.tool, args)
		if r.IsError != c.missing || !strings.Contains(r.Text, c.want) {
			t.Fatalf("%s %s: %s", c.tool, args, r.Text)
		}
		entries, err := log.Read()
		if err != nil || len(entries) != 1 {
			t.Fatalf("log for %s: %v %v", args, entries, err)
		}
		entry := entries[0]
		if entry.Args[c.key] != c.want || strings.Contains(entry.Summary, "private") || strings.Contains(entry.Summary, "#details") {
			t.Errorf("%s: logged %v %q", c.name, entry.Args, entry.Summary)
		}
	}
}
