package main

import (
	"bytes"
	"context"
	"reflect"
	"strings"
	"testing"
)

func cli(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	t.Setenv("NONNOFACTORY_HOME", t.TempDir())
	return cliWithInput(t, "", args...)
}

// cliWithInput runs the CLI with the given standard input and leaves the
// state directory as the caller set it.
func cliWithInput(t *testing.T, input string, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := run(context.Background(), args, strings.NewReader(input), &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestExitCodes(t *testing.T) {
	if code, _, errOut := cli(t); code != 2 || !strings.Contains(errOut, "Usage:") {
		t.Errorf("no arguments: code %d", code)
	}
	if code, _, _ := cli(t, "nope"); code != 2 {
		t.Errorf("unknown command: code %d", code)
	}
	if code, out, _ := cli(t, "version"); code != 0 || !strings.Contains(out, "evidence-v0.md") {
		t.Errorf("version: code %d, out %q", code, out)
	}
	if code, _, _ := cli(t, "attest", "--base", "x"); code != 2 {
		t.Errorf("attest without a candidate: code %d", code)
	}
	if code, _, _ := cli(t, "run", "--task", "x"); code != 2 {
		t.Errorf("run without a command: code %d", code)
	}
	if code, _, _ := cli(t, "run", "--", "true"); code != 2 {
		t.Errorf("run without a task: code %d", code)
	}
	if code, _, _ := cli(t, "demo-repo"); code != 2 {
		t.Errorf("demo-repo without a directory: code %d", code)
	}
	if code, _, _ := cli(t, "apply"); code != 2 {
		t.Errorf("apply without a bundle: code %d", code)
	}
	if code, out, _ := cli(t, "key"); code != 0 || !strings.HasPrefix(out, "sha256:") {
		t.Errorf("key: code %d, out %q", code, out)
	}
	if code, _, _ := cli(t, "verify"); code != 2 {
		t.Errorf("verify without a bundle: code %d", code)
	}
	if code, _, errOut := cli(t, "verify", t.TempDir()); code != 1 || !strings.Contains(errOut, "REJECTED") {
		t.Errorf("verify of an empty directory: code %d, stderr %q", code, errOut)
	}
}

func TestFlagsFirst(t *testing.T) {
	got := flagsFirst([]string{"bundle", "--trusted-key", "k", "--replay"}, map[string]bool{"trusted-key": true})
	want := []string{"--trusted-key", "k", "--replay", "bundle"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
