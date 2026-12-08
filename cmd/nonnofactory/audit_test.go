package main

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Audit B-03: the version given to the linker, as the release workflow does,
// is the version the binary reports and writes into evidence.
func TestBuildTimeVersionIsReported(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	bin := filepath.Join(t.TempDir(), "nonnofactory")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.Command("go", "build", "-ldflags",
		"-X github.com/Nonnotech/NonnoFactory/internal/app.buildVersion=v9.8.7", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	out, err := exec.Command(bin, "version").Output()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(out), "nonnofactory 9.8.7\n") {
		t.Fatalf("version output: %q", out)
	}
}

// Audit B-21: flags that only mean something with --replay are not ignored
// in silence.
func TestReplayOnlyFlagsNeedReplay(t *testing.T) {
	for _, flag := range []string{"--repo", "--policy", "--base"} {
		code, _, errOut := cli(t, "verify", "bundle", flag, "x")
		if code != 2 || !strings.Contains(errOut, "--replay") {
			t.Errorf("%s without --replay: code %d, %q", flag, code, errOut)
		}
	}
}
