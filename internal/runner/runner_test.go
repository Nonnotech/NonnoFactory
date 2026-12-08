package runner

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// The tests re-execute the test binary as a helper so they need no shell.
func TestMain(m *testing.M) {
	switch os.Getenv("RUNNER_HELPER") {
	case "":
		os.Exit(m.Run())
	case "env":
		os.Stdout.WriteString(strings.Join(os.Environ(), "\n"))
		os.Exit(0)
	case "exit3":
		os.Exit(3)
	case "sleep":
		time.Sleep(30 * time.Second)
	case "flood":
		chunk := strings.Repeat("x", 64<<10)
		for i := 0; i < 40; i++ {
			os.Stdout.WriteString(chunk)
		}
		os.Exit(0)
	}
}

func self(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return exe
}

// AT-12: secrets in the host environment do not reach a check.
func TestEnvDropsSecrets(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "ghp_secret")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "aws_secret")
	t.Setenv("GOFLAGS", "-mod=vendor")
	env := append(Env(t.TempDir()), "RUNNER_HELPER=env")
	res, err := Run(context.Background(), t.TempDir(), []string{self(t)}, time.Minute, env)
	if err != nil {
		t.Fatal(err)
	}
	out := string(res.Output)
	for _, leak := range []string{"ghp_secret", "aws_secret", "-mod=vendor"} {
		if strings.Contains(out, leak) {
			t.Errorf("%q leaked into the check environment", leak)
		}
	}
	for _, want := range []string{"GOPROXY=off", "GOWORK=off"} {
		if !strings.Contains(out, want) {
			t.Errorf("%s is missing from the check environment", want)
		}
	}
}

func TestExitCodeTimeoutAndOutputCap(t *testing.T) {
	run := func(mode string, timeout time.Duration) Result {
		t.Helper()
		res, err := Run(context.Background(), t.TempDir(), []string{self(t)}, timeout,
			append(Env(t.TempDir()), "RUNNER_HELPER="+mode))
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if res := run("exit3", time.Minute); res.ExitCode != 3 || res.TimedOut {
		t.Errorf("exit3: %+v", res)
	}
	if res := run("sleep", 300*time.Millisecond); !res.TimedOut || res.ExitCode == 0 {
		t.Errorf("a timed out command must be reported as timed out and never as success: exit=%d timedOut=%v",
			res.ExitCode, res.TimedOut)
	}
	if res := run("flood", time.Minute); !res.Truncated || len(res.Output) != MaxOutput {
		t.Errorf("flood: truncated=%v len=%d", res.Truncated, len(res.Output))
	}
}

func TestMissingCommandIsAnErrorNotAResult(t *testing.T) {
	_, err := Run(context.Background(), t.TempDir(), []string{"nonnofactory-no-such-binary"}, time.Second, nil)
	if err == nil {
		t.Fatal("want an error")
	}
	if _, ok := err.(*exec.ExitError); ok {
		t.Fatal("a command that never started is not an exit status")
	}
}
