package engine

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"ucu/internal/journal"
	"ucu/internal/platform"
)

func TestRejectedInputsStayOutOfLog(t *testing.T) {
	e := New(nil)
	path := filepath.Join(t.TempDir(), "actions.jsonl")
	e.Journal = journal.Open(path)
	log := journal.NewReader(path)
	for _, c := range []struct{ tool, args, secret string }{
		{"browser_type", `{"tab_id":3,"element":8,"Text":654321}`, "654321"},
		{"set_value", `{"value":1234.5}`, "1234.5"},
		{"browser_key", `{"key":["private"]}`, "private"},
		{"run_script", `{"code":{"source":"private"}}`, "private"},
		{"batch", `{"steps":"[{\"tool\":\"type_text\",\"args\":{\"text\":\"private\"}}]"}`, "private"},
		{"batch", `{"steps":[{"tool":"type_text","args":{"text":654321}}]}`, "654321"},
	} {
		if r := e.Call("s", "test", c.tool, json.RawMessage(c.args)); !r.IsError {
			t.Fatalf("%s accepted %s", c.tool, c.args)
		}
		entries, err := log.Read()
		if err != nil || len(entries) == 0 {
			t.Fatalf("missing log for %s: %v", c.tool, err)
		}
		for _, entry := range entries {
			args, _ := json.Marshal(entry.Args)
			if strings.Contains(string(args), c.secret) || strings.Contains(entry.Summary, c.secret) {
				t.Errorf("%s logged rejected input: %s %s", entry.Tool, args, entry.Summary)
			}
		}
	}
}

func TestUnrecognizedInputNamesInLog(t *testing.T) {
	e := New(nil)
	path := filepath.Join(t.TempDir(), "actions.jsonl")
	e.Journal = journal.Open(path)
	r := e.Call("s", "test", "batch", json.RawMessage(`{"steps":[
		{"tool":"type_text","args":{"element":42,"content":"private","input":654321,"password":["private"]}}
	]}`))
	tells(t, r, true, "text is empty")
	entries, err := journal.NewReader(path).Read()
	if err != nil || len(entries) != 2 {
		t.Fatalf("step and batch: %v %v", entries, err)
	}
	for _, entry := range entries {
		args, _ := json.Marshal(entry.Args)
		if strings.Contains(string(args), "private") || strings.Contains(string(args), "654321") || !strings.Contains(string(args), `"element":42`) {
			t.Errorf("%s logged %s", entry.Tool, args)
		}
	}
}

func TestSearchTermsStayOutOfLog(t *testing.T) {
	original := appsOf
	t.Cleanup(func() { appsOf = original })
	appsOf = func() ([]platform.App, error) { return nil, nil }
	e := New(nil)
	path := filepath.Join(t.TempDir(), "actions.jsonl")
	e.Journal = journal.Open(path)
	fakeExtension(t, e.Browser, func(command string) map[string]any {
		if command == "find" {
			return map[string]any{"matches": 1, "totalLines": 3, "shown": 1, "text": "private", "title": "Search: private"}
		}
		return map[string]any{"tabId": 11, "title": "Orders", "url": "https://shop.example/", "origin": "https://shop.example"}
	})
	tells(t, e.Call("s", "test", "batch", json.RawMessage(`{"steps":[
		{"tool":"wait_for","args":{"text":"private","timeout":1e-9}}
	]}`)), true, "private")
	tells(t, e.Call("s", "test", "browser_find", json.RawMessage(`{"tab_id":11,"text":"private"}`)), false, "private", "Matched 1")
	tells(t, runProgram(e, `tab(11).waitFor({role:"textbox", value:"private"}, {timeout:0})`), true, "private")
	entries, err := journal.NewReader(path).Read()
	if err != nil || len(entries) < 5 {
		t.Fatalf("missing calls: %v %v", entries, err)
	}
	for _, entry := range entries {
		args, _ := json.Marshal(entry.Args)
		if strings.Contains(string(args), "private") || strings.Contains(entry.Summary, "private") {
			t.Errorf("%s logged %s %s", entry.Tool, args, entry.Summary)
		}
	}
}
