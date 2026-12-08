package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

func errorCode(t *testing.T, m map[string]any) float64 {
	t.Helper()
	e, ok := m["error"].(map[string]any)
	if !ok {
		t.Fatalf("want an error, got %v", m)
	}
	return e["code"].(float64)
}

// Audit B-07: a client does not choose where the server writes.
func TestClientCannotChooseTheOutputDirectory(t *testing.T) {
	msgs := exchange(t,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"demo_run","arguments":{"out_dir":"/tmp/anywhere"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"evidence_verify","arguments":{"bundle_dir":"\\\\host\\share\\bundle"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"evidence_verify","arguments":{"bundle_dir":"//host/share/bundle"}}}`,
	)
	for i, m := range msgs {
		if code := errorCode(t, m); code != -32602 {
			t.Errorf("message %d: code %v", i+1, code)
		}
	}
	for _, tl := range tools {
		schema, err := json.Marshal(tl.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(schema), "out_dir") {
			t.Errorf("tool %s still offers out_dir", tl.Name)
		}
	}
}

// Audit B-17: malformed traffic gets the right answer or none, and a huge
// line is refused without being buffered.
func TestProtocolEdgeCases(t *testing.T) {
	huge := `{"jsonrpc":"2.0","id":9,"method":"ping","params":{"pad":"` + strings.Repeat("a", MaxMessage) + `"}}`
	msgs := exchange(t,
		`[{"jsonrpc":"2.0","id":1,"method":"ping"}]`,
		`{"jsonrpc":"1.0","id":2,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":7,"result":{}}`, // a response from the client: no answer
		`not json`,
		huge,
		`{"jsonrpc":"2.0","id":3,"method":"ping"}`,
	)
	if len(msgs) != 5 {
		t.Fatalf("want 5 answers, got %d: %v", len(msgs), msgs)
	}
	if code := errorCode(t, msgs[0]); code != -32600 {
		t.Errorf("batch: code %v", code)
	}
	if code := errorCode(t, msgs[1]); code != -32600 || msgs[1]["id"].(float64) != 2 {
		t.Errorf("wrong version: %v", msgs[1])
	}
	if code := errorCode(t, msgs[2]); code != -32700 {
		t.Errorf("not json: code %v", code)
	}
	if code := errorCode(t, msgs[3]); code != -32600 {
		t.Errorf("huge line: code %v", code)
	}
	if msgs[4]["id"].(float64) != 3 || msgs[4]["error"] != nil {
		t.Errorf("the server must keep working after bad input: %v", msgs[4])
	}
}

// Audit B-06: the server stops when cancelled, even while waiting for input.
func TestServeStopsWhenCancelled(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, pr, &bytes.Buffer{}) }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != context.Canceled {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Serve kept waiting for input after it was cancelled")
	}
}
