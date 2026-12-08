// Package mcp serves NonnoFactory over the Model Context Protocol using the
// stdio transport: one JSON-RPC 2.0 message per line.
//
// The server is a thin shell over package app. It has no authority the CLI
// does not have, and it never accepts a command to execute from the client.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/Nonnotech/NonnoFactory/internal/app"
)

var supportedVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func object(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

var tools = []tool{
	{
		Name:        "doctor",
		Description: "Check that this machine can run NonnoFactory: toolchain, temp dir, pinned fixture, state dir.",
		InputSchema: object(map[string]any{}),
	},
	{
		Name: "demo_run",
		Description: "Run the built-in fixture flow: a real failing test on a pinned base, a recorded fix applied by a " +
			"deterministic adapter, independent checks on the frozen candidate, and a signed evidence bundle. " +
			"The result is fixture evidence, not evidence about any real repository. The bundle is written under " +
			"the server's own state directory; a client does not choose where the server writes.",
		InputSchema: object(map[string]any{
			"isolation": map[string]any{"type": "string", "enum": []string{"process", "container"}, "description": "Default: process"},
		}),
	},
	{
		Name: "evidence_verify",
		Description: "Verify an evidence bundle offline: signature, artifact digests, policy digest, change scope and " +
			"the complete expected check set. Without trusted_key the result proves integrity, not origin. " +
			"With replay, the checks are re-run from built-in policy, and only for a bundle whose candidate is " +
			"the recorded fix of the built-in fixture: any other candidate is code the client supplied, and a " +
			"key the client names proves nothing to the server. Replay of a repository bundle is not offered " +
			"over MCP either, because it would run commands from a policy the client chooses; use the CLI.",
		InputSchema: object(map[string]any{
			"bundle_dir":        map[string]any{"type": "string", "description": "Path of the bundle directory"},
			"trusted_key":       map[string]any{"type": "string", "description": "Key id (sha256:…) the bundle must be signed with"},
			"require_isolation": map[string]any{"type": "string", "enum": []string{"process", "container"}, "description": "Reject evidence produced with another isolation"},
			"replay":            map[string]any{"type": "boolean", "description": "Re-run the checks (only the recorded fix of the built-in fixture)"},
		}, "bundle_dir"),
	},
}

func textResult(text string, isError bool) map[string]any {
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
		"isError": isError,
	}
}

func strictArgs(raw json.RawMessage, v any) error {
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func callTool(ctx context.Context, name string, args json.RawMessage) (map[string]any, *rpcError) {
	var out bytes.Buffer
	badArgs := func(err error) (map[string]any, *rpcError) {
		return nil, &rpcError{Code: -32602, Message: "invalid arguments: " + err.Error()}
	}
	switch name {
	case "doctor":
		if err := strictArgs(args, &struct{}{}); err != nil {
			return badArgs(err)
		}
		ok := app.Doctor(ctx, &out)
		return textResult(out.String(), !ok), nil

	case "demo_run":
		var a struct {
			Isolation string `json:"isolation"`
		}
		if err := strictArgs(args, &a); err != nil {
			return badArgs(err)
		}
		state, err := app.StateDir()
		if err != nil {
			return textResult("error: "+err.Error(), true), nil
		}
		res, err := app.Demo(ctx, filepath.Join(state, "evidence"), a.Isolation, &out)
		if err != nil {
			return textResult(out.String()+"error: "+err.Error(), true), nil
		}
		fmt.Fprintf(&out, "evidence  %s\nkey_id    %s\n", res.BundleDir, res.KeyID)
		return textResult(out.String(), res.Manifest.Verdict != "verified"), nil

	case "evidence_verify":
		var a struct {
			BundleDir        string `json:"bundle_dir"`
			TrustedKey       string `json:"trusted_key"`
			RequireIsolation string `json:"require_isolation"`
			Replay           bool   `json:"replay"`
		}
		if err := strictArgs(args, &a); err != nil {
			return badArgs(err)
		}
		if a.BundleDir == "" {
			return badArgs(errors.New("bundle_dir is required"))
		}
		if strings.HasPrefix(a.BundleDir, `\\`) || strings.HasPrefix(a.BundleDir, "//") {
			return badArgs(errors.New("bundle_dir must be a local path, not a network or device path"))
		}
		// No Repo and no PolicyFile: replay can only use built-in fixture
		// policy, so a client can never choose the commands that run. The key
		// is the client's choice too, so it does not make the bundle's code
		// trusted: replay is limited to the recorded fix.
		rep, err := app.Verify(ctx, app.VerifyRequest{
			Bundle: a.BundleDir, TrustedKey: a.TrustedKey, RequireIsolation: a.RequireIsolation, Replay: a.Replay,
			KeyChosenByClient: true,
		}, &out)
		if err != nil {
			return textResult(out.String()+"REJECTED: "+err.Error(), true), nil
		}
		return textResult(out.String(), rep.Manifest.Verdict != "verified"), nil
	}
	return nil, &rpcError{Code: -32602, Message: "unknown tool: " + name}
}

func handle(ctx context.Context, req request) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		version := supportedVersions[0]
		for _, v := range supportedVersions {
			if v == p.ProtocolVersion {
				version = v
			}
		}
		return map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "nonnofactory", "version": app.Version},
			"instructions": "NonnoFactory produces and verifies evidence for code changes. " +
				"Results labelled fixture evidence say nothing about a real repository.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": tools}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, &rpcError{Code: -32602, Message: "invalid params"}
		}
		return callTool(ctx, p.Name, p.Arguments)
	}
	return nil, &rpcError{Code: -32601, Message: "method not found: " + req.Method}
}

// MaxMessage bounds one request line. A longer line is answered with an
// error and skipped, so a client cannot make the server buffer without limit.
const MaxMessage = 4 << 20

type inbound struct {
	line    []byte
	tooLong bool
	err     error
}

// readLines delivers the lines of in. It runs in its own goroutine so that
// Serve can stop waiting when it is cancelled; the goroutine itself ends
// when in is closed.
func readLines(in io.Reader, ch chan<- inbound) {
	r := bufio.NewReaderSize(in, 64<<10)
	for {
		var line []byte
		tooLong := false
		for {
			part, err := r.ReadSlice('\n')
			if !tooLong {
				if len(line)+len(part) > MaxMessage {
					tooLong, line = true, nil
				} else {
					line = append(line, part...)
				}
			}
			if errors.Is(err, bufio.ErrBufferFull) {
				continue
			}
			if tooLong || len(line) > 0 {
				ch <- inbound{line: line, tooLong: tooLong}
			}
			if err != nil {
				ch <- inbound{err: err}
				return
			}
			break
		}
	}
}

func rpcFail(id json.RawMessage, code int, msg string) response {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	return response{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: msg}}
}

// answer returns the response to one line, or nil when none is due.
func answer(ctx context.Context, line []byte) *response {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return nil
	}
	if line[0] == '[' {
		r := rpcFail(nil, -32600, "batches are not supported; send one request per line")
		return &r
	}
	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		r := rpcFail(nil, -32700, "parse error")
		return &r
	}
	if req.JSONRPC != "2.0" {
		r := rpcFail(req.ID, -32600, "not a JSON-RPC 2.0 message")
		return &r
	}
	if req.Method == "" || len(req.ID) == 0 {
		return nil // a response from the client, or a notification
	}
	res, rerr := handle(ctx, req)
	return &response{JSONRPC: "2.0", ID: req.ID, Result: res, Error: rerr}
}

// Serve reads requests from in and writes responses to out until in is
// closed or ctx is cancelled.
func Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	ch := make(chan inbound, 1)
	go readLines(in, ch)
	enc := json.NewEncoder(out)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case m := <-ch:
			if m.err != nil {
				if errors.Is(m.err, io.EOF) {
					return nil
				}
				return m.err
			}
			var resp *response
			if m.tooLong {
				r := rpcFail(nil, -32600, "request too large")
				resp = &r
			} else {
				resp = answer(ctx, m.line)
			}
			if resp != nil {
				if err := enc.Encode(resp); err != nil {
					return err
				}
			}
		}
	}
}
