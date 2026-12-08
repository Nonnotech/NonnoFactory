// Package runner executes one trusted command with a timeout, a bounded
// output buffer and an allow-listed environment.
//
// This is process hygiene, not a sandbox: the command can still read the
// host file system and use the network. See docs/ARCHITECTURE.md.
package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// MaxOutput is the number of combined stdout and stderr bytes kept per run.
const MaxOutput = 1 << 20

// Result is the observed outcome of a command that started.
type Result struct {
	ExitCode  int
	TimedOut  bool
	Duration  time.Duration
	Output    []byte
	Truncated bool
}

type capped struct {
	mu        sync.Mutex
	buf       []byte
	truncated bool
}

func (c *capped) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if room := MaxOutput - len(c.buf); room < len(p) {
		c.truncated = true
		if room > 0 {
			c.buf = append(c.buf, p[:room]...)
		}
	} else {
		c.buf = append(c.buf, p...)
	}
	return len(p), nil
}

// passthrough lists the host variables a check may see. Everything else,
// including tokens and cloud credentials, is dropped.
var passthrough = []string{
	"PATH", "PATHEXT", "SystemRoot", "SystemDrive", "ComSpec",
	"TEMP", "TMP", "TMPDIR", "HOME", "USERPROFILE", "GOROOT",
}

// Env builds the environment for a check. cacheDir receives build caches so
// that nothing is written to the user's own caches.
func Env(cacheDir string) []string {
	var env []string
	for _, kv := range os.Environ() {
		name, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		for _, allowed := range passthrough {
			if strings.EqualFold(name, allowed) {
				env = append(env, kv)
				break
			}
		}
	}
	return append(env,
		"GOCACHE="+cacheDir,
		"GOENV=off",
		"GOFLAGS=",
		"GOPROXY=off",
		"GOWORK=off",
		"GOTOOLCHAIN=local",
		"CGO_ENABLED=0",
	)
}

// Run executes argv in dir. An error is returned only when the command could
// not be started; a non-zero exit or a timeout is reported in Result.
func Run(ctx context.Context, dir string, argv []string, timeout time.Duration, env []string) (Result, error) {
	if len(argv) == 0 {
		return Result{}, errors.New("runner: empty argv")
	}
	if timeout <= 0 {
		return Result{}, errors.New("runner: timeout must be positive")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	out := &capped{}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdout = out
	cmd.Stderr = out
	cmd.WaitDelay = 5 * time.Second

	start := time.Now()
	if err := cmd.Start(); err != nil {
		return Result{}, fmt.Errorf("runner: cannot start %q: %w", argv[0], err)
	}
	err := cmd.Wait()
	res := Result{
		Duration:  time.Since(start),
		Output:    out.buf,
		Truncated: out.truncated,
		TimedOut:  ctx.Err() == context.DeadlineExceeded,
	}
	switch {
	case err == nil:
		res.ExitCode = 0
	case cmd.ProcessState != nil:
		res.ExitCode = cmd.ProcessState.ExitCode()
		if res.ExitCode == 0 {
			res.ExitCode = -1 // killed or pipes abandoned: never report success
		}
	default:
		res.ExitCode = -1
	}
	return res, nil
}
