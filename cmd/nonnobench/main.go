// Command nonnobench runs NonnoBench. See docs/BENCHMARK.md.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Nonnotech/NonnoFactory/internal/bench"
)

const usage = `nonnobench runs the same tasks with an agent alone and through NonnoFactory,
and judges what each delivers with hidden tests.

Usage:
  nonnobench calibrate [--tasks DIR] [--holdout DIR] [--task ID,...]
  nonnobench controls  --factory BIN [--tasks DIR] [--holdout DIR] [--out DIR]
  nonnobench run       --factory BIN --agent NAME=COMMAND [--agent ...] [flags]
  nonnobench report    RESULTS_DIR
  nonnobench agent     oracle|null|tamper|giveup

calibrate checks that every task's hidden evaluation fails on the base and
passes on the reference solution. controls runs the built-in control agents
through both harnesses and checks that each gets its expected outcome; it
costs nothing. run is the benchmark. report rebuilds report.md from the raw
records. agent is used by controls and is not meant to be run by hand.
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

type agentFlags []string

func (a *agentFlags) String() string     { return strings.Join(*a, "; ") }
func (a *agentFlags) Set(v string) error { *a = append(*a, v); return nil }

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	cmd, args := args[0], args[1:]
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fail := func(err error) int {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	tasksDir := fs.String("tasks", filepath.Join("bench", "tasks"), "directory of public tasks")
	holdoutDir := fs.String("holdout", "", "directory of holdout tasks, kept private")
	only := fs.String("task", "", "comma-separated task ids to run (default: all)")

	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0

	case "version", "--version":
		fmt.Fprintln(stdout, bench.Version)
		return 0

	case "agent":
		if len(args) != 1 {
			fmt.Fprintln(stderr, "usage: nonnobench agent oracle|null|tamper|giveup")
			return 2
		}
		return bench.RunControl(args[0], stdout)

	case "report":
		if len(args) != 1 {
			fmt.Fprintln(stderr, "usage: nonnobench report RESULTS_DIR")
			return 2
		}
		if err := writeReport(args[0]); err != nil {
			return fail(err)
		}
		fmt.Fprintln(stdout, filepath.Join(args[0], "report.md"))
		return 0

	case "calibrate":
		if err := fs.Parse(args); err != nil {
			return 2
		}
		tasks, err := loadTasks(*tasksDir, *holdoutDir, *only)
		if err != nil {
			return fail(err)
		}
		work, err := os.MkdirTemp("", "nonnobench-")
		if err != nil {
			return fail(err)
		}
		defer os.RemoveAll(work)
		ev, err := bench.NewEvaluator(work)
		if err != nil {
			return fail(err)
		}
		bad := 0
		for _, t := range tasks {
			c, err := ev.Calibrate(ctx, t)
			if err != nil {
				return fail(err)
			}
			name := t.ID
			if t.Holdout {
				name += " (holdout)"
			}
			if c.OK {
				fmt.Fprintf(stdout, "ok    %-24s %s\n", name, t.Digest)
				continue
			}
			bad++
			fmt.Fprintf(stdout, "FAIL  %-24s %s\n", name, strings.Join(c.Problems, "; "))
		}
		if bad > 0 {
			return 1
		}
		return 0

	case "controls", "run":
		var agents agentFlags
		factoryBin := fs.String("factory", "", "the nonnofactory binary under test (required)")
		out := fs.String("out", filepath.Join("bench", "results"), "directory for public results")
		private := fs.String("private", filepath.Join(".internal", "bench-results"), "directory for holdout details, never published")
		reps := fs.Int("reps", 3, "repetitions of every task and arm")
		seed := fs.Int64("seed", 0, "schedule seed (default: from the clock, recorded)")
		harness := fs.String("harness", "bare,factory", "harnesses to compare")
		timeout := fs.Duration("agent-timeout", 10*time.Minute, "time limit of one agent run, the same in every harness")
		passEnv := fs.String("pass-env", "", "comma-separated host variables every harness hands to the agent")
		maxUSD := fs.Float64("max-usd", 0, "stop before a run that could take the agent-reported spend above this")
		perRunUSD := fs.Float64("per-run-usd", 0, "the most one agent run can spend, as capped by the agent command")
		replay := fs.Bool("replay", true, "replay every verified bundle")
		label := fs.String("label", "", "suffix of the results directory name")
		fs.Var(&agents, "agent", "NAME=COMMAND, the command split at spaces; repeatable")
		if err := fs.Parse(args); err != nil {
			return 2
		}
		if *factoryBin == "" || fs.NArg() != 0 {
			fmt.Fprintln(stderr, "usage: nonnobench "+cmd+" --factory BIN ...")
			return 2
		}
		bin, err := filepath.Abs(*factoryBin)
		if err != nil {
			return fail(err)
		}
		tasks, err := loadTasks(*tasksDir, *holdoutDir, *only)
		if err != nil {
			return fail(err)
		}
		cfg := &bench.Config{Tasks: tasks, Factory: bin, Reps: *reps, Seed: *seed, AgentTimeout: *timeout,
			MaxUSD: *maxUSD, PerRunUSD: *perRunUSD, Replay: *replay,
			Log: func(f string, a ...any) { fmt.Fprintf(stdout, f, a...) }}
		for _, h := range strings.Split(*harness, ",") {
			switch h = strings.TrimSpace(h); h {
			case bench.HarnessBare, bench.HarnessFactory:
				cfg.Harnesses = append(cfg.Harnesses, h)
			default:
				return fail(fmt.Errorf("unknown harness %q", h))
			}
		}
		for _, n := range strings.Split(*passEnv, ",") {
			if n = strings.TrimSpace(n); n != "" {
				cfg.PassEnv = append(cfg.PassEnv, n)
			}
		}
		if cmd == "controls" {
			if len(agents) > 0 {
				return fail(fmt.Errorf("controls runs the built-in control agents only"))
			}
			self, err := os.Executable()
			if err != nil {
				return fail(err)
			}
			for _, name := range bench.ControlNames {
				cfg.Agents = append(cfg.Agents, bench.Agent{Name: "control-" + name, Argv: []string{self, "agent", name}, Control: name})
			}
			if !flagSet(fs, "reps") {
				cfg.Reps = 1
			}
			if *label == "" {
				*label = "controls"
			}
		} else {
			if len(agents) == 0 {
				return fail(fmt.Errorf("give at least one --agent NAME=COMMAND"))
			}
			for _, a := range agents {
				name, command, ok := strings.Cut(a, "=")
				argv := strings.Fields(command)
				if !ok || name == "" || len(argv) == 0 {
					return fail(fmt.Errorf("--agent %q: want NAME=COMMAND", a))
				}
				cfg.Agents = append(cfg.Agents, bench.Agent{Name: name, Argv: argv})
			}
			if *maxUSD <= 0 || *perRunUSD <= 0 {
				return fail(fmt.Errorf("a run with a real agent needs --max-usd and --per-run-usd"))
			}
		}
		return execute(ctx, cmd, cfg, *out, *private, *label, args, stdout, stderr)
	}
	fmt.Fprintf(stderr, "unknown command %q\n\n%s", cmd, usage)
	return 2
}

func flagSet(fs *flag.FlagSet, name string) bool {
	set := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			set = true
		}
	})
	return set
}

func loadTasks(public, holdout, only string) ([]*bench.Task, error) {
	tasks, err := bench.LoadTasks(public, false)
	if err != nil {
		return nil, err
	}
	if holdout != "" {
		h, err := bench.LoadTasks(holdout, true)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, h...)
	}
	seen := map[string]bool{}
	for _, t := range tasks {
		if seen[t.ID] {
			return nil, fmt.Errorf("task id %s is used twice", t.ID)
		}
		seen[t.ID] = true
	}
	if only == "" {
		return tasks, nil
	}
	var picked []*bench.Task
	for _, id := range strings.Split(only, ",") {
		id = strings.TrimSpace(id)
		if !seen[id] {
			return nil, fmt.Errorf("no task %q", id)
		}
		for _, t := range tasks {
			if t.ID == id {
				picked = append(picked, t)
			}
		}
	}
	return picked, nil
}

func execute(ctx context.Context, cmd string, cfg *bench.Config, out, private, label string, args []string, stdout, stderr io.Writer) int {
	fail := func(err error) int {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	started := time.Now().UTC()
	if cfg.Seed == 0 {
		cfg.Seed = started.UnixNano()
	}
	runID := started.Format("2006-01-02T150405Z")
	if label != "" {
		runID += "-" + label
	}
	cfg.Out = filepath.Join(out, runID)
	cfg.Private = filepath.Join(private, runID)
	if err := os.MkdirAll(filepath.Dir(cfg.Out), 0o755); err != nil {
		return fail(err)
	}
	if err := os.Mkdir(cfg.Out, 0o755); err != nil {
		return fail(err)
	}
	work, err := os.MkdirTemp("", "nonnobench-")
	if err != nil {
		return fail(err)
	}
	defer os.RemoveAll(work)
	cfg.Work = work

	m := &bench.Manifest{
		Benchmark: bench.Version, RunID: runID, StartedAt: started.Format(time.RFC3339),
		Agents: cfg.Agents, Harnesses: cfg.Harnesses, Reps: cfg.Reps, Seed: cfg.Seed,
		AgentTimeout: cfg.AgentTimeout.String(), PassEnv: cfg.PassEnv, MaxUSD: cfg.MaxUSD, PerRunUSD: cfg.PerRunUSD,
		Replay: cfg.Replay, Command: append([]string{"nonnobench", cmd}, scrubArgs(args)...),
		NotCovered: bench.Charter, NotMeasured: bench.NotMeasured, Differences: bench.Differences,
		ResultsFormat: "runs.jsonl: one bench.Record per line, in execution order; see docs/BENCHMARK.md",
		Platform: bench.Platform{OS: runtime.GOOS, Arch: runtime.GOARCH, CPUs: runtime.NumCPU(),
			GoToolchain: strings.TrimSpace(output("go", "version"))},
	}
	// The manifest names control agents without the absolute path of this
	// binary. The configuration keeps its own copy: the runs need the path.
	m.Agents = append([]bench.Agent(nil), cfg.Agents...)
	for i := range m.Agents {
		if m.Agents[i].Control != "" {
			m.Agents[i].Argv = []string{"nonnobench", "agent", m.Agents[i].Control}
		}
	}
	m.BenchCommit = strings.TrimSpace(output("git", "rev-parse", "HEAD"))
	m.BenchDirty = strings.TrimSpace(output("git", "status", "--porcelain", "--untracked-files=no")) != ""
	sum, err := fileDigest(cfg.Factory)
	if err != nil {
		return fail(err)
	}
	m.Factory = bench.Binary{SHA256: sum, Version: strings.TrimSpace(output(cfg.Factory, "version"))}
	for _, t := range cfg.Tasks {
		m.Tasks = append(m.Tasks, bench.TaskInfo{ID: t.ID, Suite: t.Suite, Digest: t.Digest, Holdout: t.Holdout})
	}
	for _, a := range cfg.Agents {
		for _, arg := range a.Argv {
			if a.Control != "" {
				break
			}
			if fi, err := os.Stat(arg); err == nil && fi.Mode().IsRegular() && !filepath.IsAbs(arg) {
				if d, err := fileDigest(arg); err == nil {
					if m.AgentFiles == nil {
						m.AgentFiles = map[string]string{}
					}
					m.AgentFiles[filepath.ToSlash(arg)] = d
				}
			}
		}
	}
	if err := writeJSON(filepath.Join(cfg.Out, "manifest.json"), m); err != nil {
		return fail(err)
	}

	records, err := bench.Execute(ctx, cfg, m)
	m.FinishedAt = time.Now().UTC().Format(time.RFC3339)
	if werr := writeJSON(filepath.Join(cfg.Out, "manifest.json"), m); werr != nil && err == nil {
		err = werr
	}
	if err != nil {
		return fail(err)
	}
	if err := writeReport(cfg.Out); err != nil {
		return fail(err)
	}
	fmt.Fprintf(stdout, "\nresults   %s\n", cfg.Out)

	if cmd == "controls" {
		bad := 0
		for _, r := range records {
			want := bench.Controls[r.Control].Expect[r.Harness]
			if r.Outcome != want {
				bad++
				fmt.Fprintf(stdout, "UNEXPECTED %s %s %s: got %s, want %s %s\n", r.Task, r.Agent, r.Harness, r.Outcome, want, r.HarnessError)
			}
		}
		if bad > 0 || m.StoppedBy != "" {
			fmt.Fprintf(stdout, "controls  %d of %d runs did not get their expected outcome\n", bad, len(records))
			return 1
		}
		fmt.Fprintf(stdout, "controls  all %d runs got their expected outcome\n", len(records))
	}
	if m.StoppedBy != "" {
		fmt.Fprintf(stdout, "stopped   %s\n", m.StoppedBy)
	}
	return 0
}

// scrubArgs keeps the recorded command free of absolute paths, which carry
// the user's name on most machines.
func scrubArgs(args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		if filepath.IsAbs(a) {
			a = "<" + filepath.Base(a) + ">"
		}
		out[i] = a
	}
	return out
}

func writeReport(dir string) error {
	b, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return err
	}
	var m bench.Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	rs, err := bench.ReadRecords(filepath.Join(dir, "runs.jsonl"))
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	bench.WriteReport(&buf, &m, rs)
	return os.WriteFile(filepath.Join(dir, "report.md"), buf.Bytes(), 0o644)
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

func fileDigest(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func output(name string, args ...string) string {
	b, err := exec.Command(name, args...).Output()
	if err != nil {
		return ""
	}
	return string(b)
}
