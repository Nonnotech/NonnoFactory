// Package runner executes one trusted command with a timeout, a bounded
// output buffer and a controlled environment, either as a host process or
// inside a container.
//
// A host process is hygiene, not a sandbox: the command can still read the
// host file system and use the network. A container confines it to one
// mounted directory and, by default, no network. See docs/ARCHITECTURE.md.
package runner

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sort"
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

// Env builds the environment for a host-process check. cacheDir receives
// build caches so that nothing is written to the user's own caches. extra
// comes from trusted policy and overrides the defaults.
func Env(cacheDir string, extra map[string]string) []string {
	vars := map[string]string{}
	for _, kv := range os.Environ() {
		name, value, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		for _, allowed := range passthrough {
			if strings.EqualFold(name, allowed) {
				vars[name] = value
				break
			}
		}
	}
	for k, v := range map[string]string{
		"GOCACHE": cacheDir, "GOENV": "off", "GOFLAGS": "", "GOPROXY": "off",
		"GOWORK": "off", "GOTOOLCHAIN": "local", "CGO_ENABLED": "0",
	} {
		vars[k] = v
	}
	for k, v := range extra {
		vars[k] = v
	}
	env := make([]string, 0, len(vars))
	for k, v := range vars {
		env = append(env, k+"="+v)
	}
	sort.Strings(env)
	return env
}

// Run executes argv in dir as a host process. An error is returned only when
// the command could not be started; a non-zero exit or a timeout is reported
// in Result. On timeout the whole process tree is killed. On Unix, processes
// the command leaves behind in its process group are killed when it exits; a
// process that moved itself to another session escapes this, and on Windows
// nothing is killed after a normal exit. Callers therefore never trust a
// directory such a command could reach without digesting it again.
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
	killTree(cmd)

	start := time.Now()
	if err := cmd.Start(); err != nil {
		return Result{}, fmt.Errorf("runner: cannot start %q: %w", argv[0], err)
	}
	err := cmd.Wait()
	// Nothing the command started may outlive it and keep writing to trees
	// that are judged later.
	killSurvivors(cmd.Process.Pid)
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

// Container describes container isolation for a check.
type Container struct {
	Image   string            // pinned by digest
	Network bool              // false: no network at all
	Env     map[string]string // from trusted policy
}

var pinnedImageRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._/:-]*@sha256:[0-9a-f]{64}$`)

// PinnedImage reports whether image is a plain image reference pinned by a
// full sha256 digest. Anything else, in particular a value that the
// container CLI would read as an option, is refused.
func PinnedImage(image string) bool { return pinnedImageRE.MatchString(image) }

// ContainerRuntime returns the container CLI to use, or an error.
func ContainerRuntime() (string, error) {
	path, err := exec.LookPath("docker")
	if err != nil {
		return "", errors.New("container isolation needs the docker CLI on PATH")
	}
	return path, nil
}

// containerArgs builds the docker command line. Only dir is mounted; all
// capabilities are dropped; the host environment is not inherited.
func containerArgs(name, dir string, argv []string, c Container) []string {
	network := "none"
	if c.Network {
		network = "bridge"
	}
	args := []string{
		"run", "--rm", "--init", "--name", name,
		"--network", network,
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		"--pids-limit", "1024", "--memory", "4g", "--cpus", "2",
		"--volume", dir + ":/work", "--workdir", "/work",
		"--tmpfs", "/tmp:exec,mode=1777",
	}
	if user := containerUser(); user != "" {
		args = append(args, "--user", user)
	}
	vars := map[string]string{
		"HOME": "/tmp", "GOCACHE": "/tmp/gocache", "GOPATH": "/tmp/go",
		"GOFLAGS": "", "GOTOOLCHAIN": "local", "CGO_ENABLED": "0",
	}
	if !c.Network {
		vars["GOPROXY"] = "off"
	}
	for k, v := range c.Env {
		vars[k] = v
	}
	names := make([]string, 0, len(vars))
	for k := range vars {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		args = append(args, "--env", k+"="+vars[k])
	}
	args = append(args, c.Image)
	return append(args, argv...)
}

// RunContainer executes argv inside a fresh container with dir mounted at
// /work. On timeout the container is killed.
func RunContainer(ctx context.Context, dir string, argv []string, timeout time.Duration, c Container) (Result, error) {
	// Before anything else, and whether or not a container runtime exists.
	if !PinnedImage(c.Image) {
		return Result{}, fmt.Errorf("runner: image %q is not pinned by digest", c.Image)
	}
	docker, err := ContainerRuntime()
	if err != nil {
		return Result{}, err
	}
	if len(argv) == 0 {
		return Result{}, errors.New("runner: empty argv")
	}
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return Result{}, err
	}
	name := "nonnofactory-" + hex.EncodeToString(b)
	// The docker CLI itself is trusted and keeps the host environment; the
	// container receives only what containerArgs passes.
	res, err := Run(ctx, dir, append([]string{docker}, containerArgs(name, dir, argv, c)...), timeout, os.Environ())
	if err != nil {
		return res, err
	}
	if res.TimedOut || ctx.Err() != nil {
		exec.Command(docker, "kill", name).Run()
	}
	// 125: the docker daemon failed; 126/127: the command could not be
	// invoked. These are infrastructure failures, not check results.
	if !res.TimedOut && res.ExitCode == 125 {
		return res, fmt.Errorf("runner: container could not be started:\n%s", res.Output)
	}
	return res, nil
}
