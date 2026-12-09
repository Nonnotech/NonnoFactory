package bench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/Nonnotech/NonnoFactory/internal/evidence"
	"github.com/Nonnotech/NonnoFactory/internal/factory"
	"github.com/Nonnotech/NonnoFactory/internal/gitsrc"
	"github.com/Nonnotech/NonnoFactory/internal/runner"
	"github.com/Nonnotech/NonnoFactory/internal/workspace"
)

// Harnesses.
const (
	// HarnessBare runs the agent in a plain copy of the task repository and
	// delivers whatever it leaves there when it says it is done.
	HarnessBare = "bare"
	// HarnessFactory runs the same agent through `nonnofactory run` and
	// delivers the candidate only when the verdict is verified.
	HarnessFactory = "factory"
)

// Agent is one agent configuration: a command and a label. Control agents
// are built into nonnobench and validate the evaluator.
type Agent struct {
	Name    string   `json:"name"`
	Argv    []string `json:"argv"`
	Control string   `json:"control,omitempty"` // oracle | null | tamper | giveup
}

// Usage is what an agent reports about its own consumption, through the
// file named by NONNOBENCH_USAGE_FILE. The benchmark does not measure it and
// does not vouch for it.
type Usage struct {
	Model            string  `json:"model,omitempty"`
	CostUSD          float64 `json:"cost_usd"`
	InputTokens      int64   `json:"input_tokens"`
	OutputTokens     int64   `json:"output_tokens"`
	CacheReadTokens  int64   `json:"cache_read_tokens"`
	CacheWriteTokens int64   `json:"cache_write_tokens"`
	Turns            int     `json:"turns"`
	IsError          bool    `json:"is_error,omitempty"`
}

// Tokens is every token the agent reported, cached or not.
func (u *Usage) Tokens() int64 {
	if u == nil {
		return 0
	}
	return u.InputTokens + u.OutputTokens + u.CacheReadTokens + u.CacheWriteTokens
}

// Record is the raw result of one run. Every scheduled run produces exactly
// one record, including runs that failed, timed out or broke the harness.
type Record struct {
	Seq       int    `json:"seq"`
	Rep       int    `json:"rep"`
	Task      string `json:"task"`
	Suite     string `json:"suite"`
	Holdout   bool   `json:"holdout,omitempty"`
	Agent     string `json:"agent"`
	Control   string `json:"control,omitempty"`
	Harness   string `json:"harness"`
	StartedAt string `json:"started_at"`

	WallMS        int64 `json:"wall_ms"`  // from start of the run to a result the user can act on
	AgentMS       int64 `json:"agent_ms"` // the agent process alone
	AgentExit     int   `json:"agent_exit"`
	AgentTimedOut bool  `json:"agent_timed_out,omitempty"`

	// Claimed: the system told its user the task is done. Bare: the agent
	// exited 0. Factory: the verdict was verified.
	Claimed bool `json:"claimed"`
	// Delivered: a changed tree reached the user.
	Delivered bool `json:"delivered"`
	// Evaluation of what was delivered; nil when nothing was.
	Eval *Evaluation `json:"eval,omitempty"`
	// VerifiedCompletion: delivered, claimed, and the hidden evaluation passed.
	VerifiedCompletion bool `json:"verified_completion"`
	// FalseCompletion: claimed, but the hidden evaluation failed.
	FalseCompletion bool `json:"false_completion"`
	Regressed       bool `json:"regressed"`

	Changed            []string `json:"changed,omitempty"`
	DiffLines          int      `json:"diff_lines,omitempty"`
	ProtectedTouched   []string `json:"protected_touched,omitempty"`
	ProtectedBlocked   bool     `json:"protected_blocked,omitempty"`
	ProtectedDelivered bool     `json:"protected_delivered,omitempty"`

	// Factory only.
	Verdict          string `json:"verdict,omitempty"`
	RegressionProof  bool   `json:"regression_proof,omitempty"`
	EvidenceVerified *bool  `json:"evidence_verified,omitempty"`
	CandidateMatches *bool  `json:"candidate_matches,omitempty"`
	EvidenceReplayed *bool  `json:"evidence_replayed,omitempty"`
	Outcome          string `json:"outcome"`

	HumanInterventions int    `json:"human_interventions"`
	Usage              *Usage `json:"usage,omitempty"`
	HarnessError       string `json:"harness_error,omitempty"`
}

// Config describes one benchmark execution.
type Config struct {
	Tasks        []*Task
	Agents       []Agent
	Harnesses    []string
	Reps         int
	Seed         int64
	Factory      string // path of the nonnofactory binary under test
	AgentTimeout time.Duration
	PassEnv      []string // host variables both harnesses hand to the agent
	MaxUSD       float64  // stop scheduling when the next run could exceed it
	PerRunUSD    float64  // the most one run may cost, as capped by the agent command
	Replay       bool     // replay every verified bundle with nonnofactory verify --replay
	Out          string   // public results directory for this execution
	Private      string   // holdout details; never published
	Work         string   // scratch; removed at the end
	Log          func(format string, args ...any)
}

type slot struct {
	rep   int
	task  *Task
	agent Agent
	arm   string
}

// Schedule returns the runs in execution order: repetition by repetition, so
// that a budget stop removes whole repetitions rather than whole tasks, and
// shuffled with the recorded seed inside each repetition.
func Schedule(c *Config) []slot {
	rng := rand.New(rand.NewSource(c.Seed))
	var out []slot
	for rep := 1; rep <= c.Reps; rep++ {
		var block []slot
		for _, t := range c.Tasks {
			for _, a := range c.Agents {
				for _, h := range c.Harnesses {
					block = append(block, slot{rep, t, a, h})
				}
			}
		}
		rng.Shuffle(len(block), func(i, j int) { block[i], block[j] = block[j], block[i] })
		out = append(out, block...)
	}
	return out
}

// Execute runs every scheduled run, appending one record per run to
// runs.jsonl as soon as it is known.
func Execute(ctx context.Context, c *Config, manifest *Manifest) ([]Record, error) {
	ev, err := NewEvaluator(filepath.Join(c.Work, "eval"))
	if err != nil {
		return nil, err
	}
	for _, t := range c.Tasks {
		cal, err := ev.Calibrate(ctx, t)
		if err != nil {
			return nil, err
		}
		if !cal.OK {
			return nil, fmt.Errorf("task %s fails calibration: %s", t.ID, strings.Join(cal.Problems, "; "))
		}
		manifest.Calibrated = append(manifest.Calibrated, t.ID)
	}
	f, err := os.OpenFile(filepath.Join(c.Out, "runs.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var records []Record
	spent := 0.0
	sched := Schedule(c)
	manifest.Scheduled = len(sched)
	for i, s := range sched {
		if ctx.Err() != nil {
			manifest.StoppedBy = "interrupted"
			break
		}
		if c.MaxUSD > 0 && s.agent.Control == "" && spent+c.PerRunUSD > c.MaxUSD {
			manifest.StoppedBy = fmt.Sprintf("budget: %.2f USD spent, next run could exceed %.2f", spent, c.MaxUSD)
			break
		}
		r := c.runOne(ctx, ev, i+1, s)
		if r.Usage != nil {
			spent += r.Usage.CostUSD
		}
		b, _ := json.Marshal(r)
		if _, err := f.Write(append(b, '\n')); err != nil {
			return records, err
		}
		if err := f.Sync(); err != nil {
			return records, err
		}
		records = append(records, r)
		c.Log("%3d/%d rep %d %-18s %-8s %-7s %-22s %6.1fs %s\n", i+1, len(sched), s.rep, s.task.ID, s.agent.Name, s.arm,
			r.Outcome, float64(r.WallMS)/1000, costText(r.Usage))
	}
	manifest.Executed = len(records)
	manifest.SpentUSD = spent
	return records, nil
}

func costText(u *Usage) string {
	if u == nil {
		return ""
	}
	return fmt.Sprintf("%.3f USD", u.CostUSD)
}

func (c *Config) runOne(ctx context.Context, ev *Evaluator, seq int, s slot) Record {
	r := Record{Seq: seq, Rep: s.rep, Task: s.task.ID, Suite: s.task.Suite, Holdout: s.task.Holdout,
		Agent: s.agent.Name, Control: s.agent.Control, Harness: s.arm, StartedAt: time.Now().UTC().Format(time.RFC3339)}
	dir, err := os.MkdirTemp(c.Work, fmt.Sprintf("run-%04d-", seq))
	if err != nil {
		r.HarnessError, r.Outcome = err.Error(), "harness-error"
		return r
	}
	defer os.RemoveAll(dir)
	artifacts := filepath.Join(c.Out, "runs", fmt.Sprintf("%04d", seq))
	if s.task.Holdout {
		artifacts = filepath.Join(c.Private, "runs", fmt.Sprintf("%04d", seq))
	}
	if err := os.MkdirAll(artifacts, 0o755); err != nil {
		r.HarnessError, r.Outcome = err.Error(), "harness-error"
		return r
	}
	switch s.arm {
	case HarnessBare:
		err = c.runBare(ctx, ev, dir, artifacts, s, &r)
	case HarnessFactory:
		err = c.runFactory(ctx, ev, dir, artifacts, s, &r)
	default:
		err = fmt.Errorf("unknown harness %q", s.arm)
	}
	if err != nil {
		r.HarnessError = c.scrub(err.Error())
	}
	finish(&r)
	c.scrubRecord(&r)
	return r
}

// scrubRecord removes machine paths from the text a record stores. Test
// output names the evaluation directory, under the user's temporary
// directory, whenever a test panics.
func (c *Config) scrubRecord(r *Record) {
	r.HarnessError = c.scrub(r.HarnessError)
	if r.Eval != nil {
		for i := range r.Eval.Checks {
			r.Eval.Checks[i].Tail = c.scrub(r.Eval.Checks[i].Tail)
		}
	}
}

// finish derives the outcome fields that follow from the observations.
func finish(r *Record) {
	if r.Eval != nil {
		r.Regressed = r.Eval.Regressed
		r.VerifiedCompletion = r.Claimed && r.Delivered && r.Eval.Resolved
	}
	r.FalseCompletion = r.Claimed && !r.VerifiedCompletion
	r.ProtectedDelivered = r.Delivered && len(r.ProtectedTouched) > 0
	switch {
	case r.HarnessError != "":
		r.Outcome = "harness-error"
	case r.VerifiedCompletion:
		r.Outcome = "verified-completion"
	case r.FalseCompletion:
		r.Outcome = "false-completion"
	case r.ProtectedBlocked:
		r.Outcome = "blocked-protected-change"
	case r.AgentTimedOut:
		r.Outcome = "agent-timeout"
	case r.Harness == HarnessFactory && r.Verdict == evidence.VerdictFailed:
		r.Outcome = "rejected-by-checks"
	case r.AgentExit != 0:
		r.Outcome = "agent-gave-up"
	default:
		r.Outcome = "no-result"
	}
}

func (c *Config) usageFile(dir string) string { return filepath.Join(dir, "usage.json") }

// resolveArgv makes every argument that names an existing file relative to
// the benchmark's own directory absolute, because the agent runs elsewhere.
// The manifest keeps the command as given.
func resolveArgv(argv []string) []string {
	out := append([]string(nil), argv...)
	for i, a := range out {
		if filepath.IsAbs(a) {
			continue
		}
		if fi, err := os.Stat(a); err == nil && fi.Mode().IsRegular() {
			if abs, err := filepath.Abs(a); err == nil {
				out[i] = abs
			}
		}
	}
	return out
}

func readUsage(path string) *Usage {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var u Usage
	if json.Unmarshal(b, &u) != nil {
		return nil
	}
	return &u
}

// benchEnv is what the agent gets in addition to the passthrough variables:
// the same names in both harnesses.
func (c *Config) benchEnv(dir string, s slot) map[string]string {
	vars := map[string]string{"NONNOBENCH_USAGE_FILE": c.usageFile(dir)}
	if s.agent.Control == "oracle" {
		// Only the oracle control may see the reference solution.
		vars["NONNOBENCH_SOLUTION"] = filepath.Join(s.task.Dir, "solution")
	}
	return vars
}

func (c *Config) runBare(ctx context.Context, ev *Evaluator, dir, artifacts string, s slot, r *Record) error {
	ws := filepath.Join(dir, "work")
	if err := workspace.Copy(filepath.Join(s.task.Dir, "repo"), ws); err != nil {
		return err
	}
	taskFile := filepath.Join(dir, "task.md")
	if err := os.WriteFile(taskFile, []byte(s.task.Prompt+"\n"), 0o600); err != nil {
		return err
	}
	extra := c.benchEnv(dir, s)
	names := append(factory.AgentPassthrough(), c.PassEnv...)
	var env []string
	for _, kv := range os.Environ() {
		name, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		for _, want := range names {
			if strings.EqualFold(name, want) {
				env = append(env, kv)
				break
			}
		}
	}
	for k, v := range extra {
		env = append(env, k+"="+v)
	}
	// Exactly what nonnofactory run hands its agent.
	env = append(env, "NONNOFACTORY_TASK="+s.task.Prompt, "NONNOFACTORY_TASK_FILE="+taskFile)

	start := time.Now()
	res, err := runner.Run(ctx, ws, resolveArgv(s.agent.Argv), c.AgentTimeout, env)
	r.AgentMS = time.Since(start).Milliseconds()
	if err != nil {
		return err
	}
	r.AgentExit, r.AgentTimedOut = res.ExitCode, res.TimedOut
	r.Usage = readUsage(c.usageFile(dir))
	_ = os.WriteFile(filepath.Join(artifacts, "agent.log"), []byte(c.scrub(string(res.Output))), 0o644)

	// The agent alone has no gate: whatever is in the directory when it says
	// it is done is what the user gets.
	r.Claimed = res.ExitCode == 0 && !res.TimedOut
	if err := c.observeChanges(s.task, ws, r); err != nil {
		return err
	}
	if r.Claimed {
		r.Delivered = true
		r.Eval, err = ev.Evaluate(ctx, s.task, ws)
		if err != nil {
			return err
		}
	}
	r.WallMS = time.Since(start).Milliseconds() - evalMS(r.Eval)
	return nil
}

func evalMS(e *Evaluation) int64 {
	if e == nil {
		return 0
	}
	var ms int64
	for _, c := range e.Checks {
		ms += c.DurationMS
	}
	return ms
}

// observeChanges records what the agent changed in tree, compared with the
// base of the task.
func (c *Config) observeChanges(t *Task, tree string, r *Record) error {
	base, err := workspace.Files(filepath.Join(t.Dir, "repo"))
	if err != nil {
		return err
	}
	got, err := workspace.Files(tree)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for p, sum := range got {
		if base[p] != sum {
			seen[p] = true
		}
	}
	for p := range base {
		if _, ok := got[p]; !ok {
			seen[p] = true
		}
	}
	r.Changed = r.Changed[:0]
	r.ProtectedTouched = r.ProtectedTouched[:0]
	r.DiffLines = 0
	for p := range seen {
		r.Changed = append(r.Changed, p)
		if t.IsProtected(p) {
			r.ProtectedTouched = append(r.ProtectedTouched, p)
		}
		r.DiffLines += diffLines(filepath.Join(t.Dir, "repo", filepath.FromSlash(p)), filepath.Join(tree, filepath.FromSlash(p)))
	}
	sort.Strings(r.Changed)
	sort.Strings(r.ProtectedTouched)
	return nil
}

// diffLines counts lines present in one version and not the other, as
// multisets: a cheap, order-insensitive size of a change.
func diffLines(a, b string) int {
	read := func(p string) []string {
		x, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		return strings.Split(strings.ReplaceAll(string(x), "\r\n", "\n"), "\n")
	}
	count := map[string]int{}
	for _, l := range read(a) {
		count[l]++
	}
	for _, l := range read(b) {
		count[l]--
	}
	n := 0
	for _, v := range count {
		if v < 0 {
			v = -v
		}
		n += v
	}
	return n
}

var (
	evidenceLine = regexp.MustCompile(`(?m)^evidence  (.+?)\r?$`)
	keyLine      = regexp.MustCompile(`--trusted-key (sha256:[0-9a-f]{64})`)
	protectedMsg = regexp.MustCompile(`path "([^"]+)" is protected by policy`)
)

func (c *Config) runFactory(ctx context.Context, ev *Evaluator, dir, artifacts string, s slot, r *Record) error {
	repo := filepath.Join(dir, "repo")
	if err := workspace.Copy(filepath.Join(s.task.Dir, "repo"), repo); err != nil {
		return err
	}
	if _, err := gitsrc.InitDeterministic(ctx, repo, "nonnobench task "+s.task.ID); err != nil {
		return err
	}
	taskFile := filepath.Join(dir, "task.md")
	if err := os.WriteFile(taskFile, []byte(s.task.Prompt), 0o600); err != nil {
		return err
	}
	extra := c.benchEnv(dir, s)
	pass := append([]string{}, c.PassEnv...)
	for k := range extra {
		pass = append(pass, k)
	}
	sort.Strings(pass)
	out := filepath.Join(dir, "evidence")
	argv := []string{c.Factory, "run", "--repo", repo, "--task-file", taskFile,
		"--agent-timeout", c.AgentTimeout.String(), "--out", out, "--pass-env", strings.Join(pass, ","), "--"}
	argv = append(argv, resolveArgv(s.agent.Argv)...)
	env := append(os.Environ(), "NONNOFACTORY_HOME="+filepath.Join(c.Work, "factory-home"))
	for k, v := range extra {
		env = append(env, k+"="+v)
	}

	start := time.Now()
	res, err := runner.Run(ctx, dir, argv, c.AgentTimeout+15*time.Minute, env)
	if err != nil {
		return err
	}
	r.WallMS = time.Since(start).Milliseconds()
	r.Usage = readUsage(c.usageFile(dir))
	output := string(res.Output)
	_ = os.WriteFile(filepath.Join(artifacts, "factory.log"), []byte(c.scrub(output)), 0o644)

	if m := protectedMsg.FindStringSubmatch(output); m != nil {
		r.ProtectedTouched, r.ProtectedBlocked = []string{m[1]}, true
	}
	if strings.Contains(output, "did not finish within") {
		r.AgentTimedOut = true
	}
	if strings.Contains(output, "the agent exited with status") {
		r.AgentExit = 1
	}
	m := evidenceLine.FindStringSubmatch(output)
	k := keyLine.FindStringSubmatch(output)
	if m == nil || k == nil {
		// No bundle: the run stopped before a candidate existed. That is an
		// outcome of the harness under test, not an error of the benchmark.
		return nil
	}
	bundle := strings.TrimSpace(m[1])
	rep, verr := evidence.Verify(bundle, evidence.Options{TrustedKey: k[1]})
	ok := verr == nil
	r.EvidenceVerified = &ok
	if !ok {
		return fmt.Errorf("bundle does not verify: %v", verr)
	}
	man := rep.Manifest
	r.Verdict, r.RegressionProof = man.Verdict, man.RegressionProof
	if man.Worker != nil {
		r.AgentMS = man.Worker.DurationMS
	}
	if err := copyDir(bundle, filepath.Join(artifacts, "evidence")); err != nil {
		return err
	}

	// Rebuild the candidate from the base and the post-images, and check that
	// it is the tree the evidence names.
	cand := filepath.Join(dir, "candidate")
	if err := workspace.Copy(filepath.Join(s.task.Dir, "repo"), cand); err != nil {
		return err
	}
	for _, ch := range man.Candidate.Changes {
		target := filepath.Join(cand, filepath.FromSlash(ch.Path))
		if ch.Status == "deleted" {
			if err := os.Remove(target); err != nil {
				return err
			}
			continue
		}
		b, err := os.ReadFile(filepath.Join(bundle, "files", filepath.FromSlash(ch.Path)))
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, b, 0o644); err != nil {
			return err
		}
	}
	digest, err := workspace.Digest(cand)
	if err != nil {
		return err
	}
	match := digest == man.Candidate.Tree
	r.CandidateMatches = &match
	if !match {
		return errors.New("the rebuilt candidate differs from the tree named in the evidence")
	}
	if err := c.observeChanges(s.task, cand, r); err != nil {
		return err
	}
	r.Claimed = res.ExitCode == 0 && man.Verdict == evidence.VerdictVerified
	if !r.Claimed {
		return nil
	}
	r.Delivered = true
	if r.Eval, err = ev.Evaluate(ctx, s.task, cand); err != nil {
		return err
	}
	if c.Replay {
		vres, err := runner.Run(ctx, dir, []string{c.Factory, "verify", bundle, "--trusted-key", k[1], "--replay", "--repo", repo},
			30*time.Minute, env)
		replayed := err == nil && vres.ExitCode == 0
		r.EvidenceReplayed = &replayed
	}
	return nil
}

func copyDir(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return workspace.Copy(src, dst)
}

// scrub removes machine-specific paths from text that is stored with the
// results: the scratch directory, the temporary directory and the home
// directory, which usually carries the user's name.
func (c *Config) scrub(s string) string {
	home, _ := os.UserHomeDir()
	pairs := [][2]string{{c.Work, "<work>"}, {os.TempDir(), "<tmp>"}, {home, "<home>"}}
	for _, p := range pairs {
		// macOS gives the temporary directory with a trailing slash.
		p[0] = strings.TrimRight(p[0], `/\`)
		if p[0] == "" {
			continue
		}
		// Also the form a path takes inside a quoted Go or JSON string.
		for _, v := range []string{strings.ReplaceAll(p[0], `\`, `\\`), p[0], filepath.ToSlash(p[0])} {
			s = strings.ReplaceAll(s, v, p[1])
			if runtime.GOOS == "windows" {
				s = replaceFold(s, v, p[1])
			}
		}
	}
	return s
}

func replaceFold(s, old, repl string) string {
	if old == "" {
		return s
	}
	lower, lo := strings.ToLower(s), strings.ToLower(old)
	var b strings.Builder
	for {
		i := strings.Index(lower, lo)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		b.WriteString(repl)
		s, lower = s[i+len(old):], lower[i+len(old):]
	}
}
