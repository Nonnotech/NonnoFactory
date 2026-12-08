package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func exchange(t *testing.T, lines ...string) []map[string]any {
	t.Helper()
	t.Setenv("NONNOFACTORY_HOME", t.TempDir())
	var out bytes.Buffer
	if err := Serve(context.Background(), strings.NewReader(strings.Join(lines, "\n")+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	var msgs []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("server wrote a non-JSON line: %q", l)
		}
		msgs = append(msgs, m)
	}
	return msgs
}

func TestHandshakeAndToolList(t *testing.T) {
	msgs := exchange(t,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"nope"}`,
	)
	if len(msgs) != 3 {
		t.Fatalf("want 3 responses (the notification gets none), got %d", len(msgs))
	}
	init := msgs[0]["result"].(map[string]any)
	if init["protocolVersion"] != "2025-03-26" {
		t.Errorf("must echo a supported client version, got %v", init["protocolVersion"])
	}
	list := msgs[1]["result"].(map[string]any)["tools"].([]any)
	names := map[string]bool{}
	for _, tl := range list {
		names[tl.(map[string]any)["name"].(string)] = true
	}
	for _, want := range []string{"doctor", "demo_run", "evidence_verify"} {
		if !names[want] {
			t.Errorf("tool %s is missing", want)
		}
	}
	if code := msgs[2]["error"].(map[string]any)["code"].(float64); code != -32601 {
		t.Errorf("unknown method must be -32601, got %v", code)
	}
}

func TestToolCalls(t *testing.T) {
	msgs := exchange(t,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"doctor","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"evidence_verify","arguments":{"bundle_dir":"does-not-exist"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"evidence_verify","arguments":{"bundle_dir":"x","argv":["rm"]}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"shell","arguments":{}}}`,
	)
	doctor := msgs[0]["result"].(map[string]any)
	text := doctor["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "fixture pin") {
		t.Errorf("doctor output missing:\n%s", text)
	}
	if bad := msgs[1]["result"].(map[string]any); bad["isError"] != true {
		t.Error("verifying a missing bundle must be a tool error")
	}
	if msgs[2]["error"] == nil {
		t.Error("unknown arguments must be refused")
	}
	if msgs[3]["error"] == nil {
		t.Error("unknown tools must be refused")
	}
}
