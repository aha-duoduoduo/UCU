package engine

import (
	"strings"
	"testing"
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
