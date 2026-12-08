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
	case "spawn":
		// A child that inherits stdout and outlives its parent unless the
		// whole tree is killed.
		child := exec.Command(os.Args[0])
		child.Env = append(os.Environ(), "RUNNER_HELPER=sleep")
		child.Stdout = os.Stdout
		child.Stderr = os.Stderr
		if err := child.Start(); err != nil {
			os.Exit(9)
		}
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
	env := append(Env(t.TempDir(), map[string]string{"GOFLAGS": "-mod=mod", "EXTRA": "1"}), "RUNNER_HELPER=env")
	res, err := Run(context.Background(), t.TempDir(), []string{self(t)}, time.Minute, env)
	if err != nil {
		t.Fatal(err)
	}
	out := string(res.Output)
	for _, leak := range []string{"ghp_secret", "aws_secret", "-mod=vendor"} { // host GOFLAGS is dropped
		if strings.Contains(out, leak) {
			t.Errorf("%q leaked into the check environment", leak)
		}
	}
	for _, want := range []string{"GOPROXY=off", "GOWORK=off", "GOFLAGS=-mod=mod", "EXTRA=1"} { // policy env wins
		if !strings.Contains(out, want) {
			t.Errorf("%s is missing from the check environment", want)
		}
	}
}

func TestExitCodeTimeoutAndOutputCap(t *testing.T) {
	run := func(mode string, timeout time.Duration) Result {
		t.Helper()
		res, err := Run(context.Background(), t.TempDir(), []string{self(t)}, timeout,
			append(Env(t.TempDir(), nil), "RUNNER_HELPER="+mode))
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

// A timed-out check must not leave its children running. The child here
// holds the output pipe, so without a tree kill Run would return only after
// its wait delay.
func TestTimeoutKillsTheWholeProcessTree(t *testing.T) {
	res, err := Run(context.Background(), t.TempDir(), []string{self(t)}, 500*time.Millisecond,
		append(Env(t.TempDir(), nil), "RUNNER_HELPER=spawn"))
	if err != nil {
		t.Fatal(err)
	}
	if !res.TimedOut {
		t.Fatal("want a timeout")
	}
	if res.Duration > 3*time.Second {
		t.Fatalf("children survived the timeout: Run took %s", res.Duration)
	}
}

func TestContainerArgsConfineTheCheck(t *testing.T) {
	args := strings.Join(containerArgs("n", "/src", []string{"go", "test"},
		Container{Image: "img@sha256:abc", Env: map[string]string{"A": "1"}}), " ")
	for _, want := range []string{
		"--network none", "--cap-drop ALL", "no-new-privileges", "--volume /src:/work",
		"--env A=1", "--env GOPROXY=off", "img@sha256:abc go test",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("missing %q in: %s", want, args)
		}
	}
	if strings.Contains(args, "--privileged") || strings.Count(args, "--volume") != 1 {
		t.Errorf("container must mount exactly one directory and never be privileged: %s", args)
	}
	for _, image := range []string{"golang:latest", "x@sha256:", "--privileged@sha256:" + strings.Repeat("a", 64)} {
		_, err := RunContainer(context.Background(), t.TempDir(), []string{"true"}, time.Second, Container{Image: image})
		// The message is checked so that a missing container runtime cannot
		// pass for a refusal.
		if err == nil || !strings.Contains(err.Error(), "not pinned by digest") {
			t.Errorf("image %q must be refused as unpinned, got %v", image, err)
		}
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
