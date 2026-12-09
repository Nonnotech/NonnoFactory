package bench

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Nonnotech/NonnoFactory/internal/runner"
	"github.com/Nonnotech/NonnoFactory/internal/workspace"
)

// CheckOutcome is the result of one evaluation command.
type CheckOutcome struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Passed     bool   `json:"passed"`
	ExitCode   int    `json:"exit_code"`
	TimedOut   bool   `json:"timed_out,omitempty"`
	DurationMS int64  `json:"duration_ms"`
	// Tail is the end of the output of a failed check. It is left out for
	// holdout tasks, whose tests must stay private.
	Tail string `json:"tail,omitempty"`
}

// Evaluation is the hidden judgement of one delivered tree.
type Evaluation struct {
	Checks []CheckOutcome `json:"checks"`
	// Resolved: every check passed on the delivered tree with the protected
	// files restored and the hidden tests added.
	Resolved bool `json:"resolved"`
	// Regressed: a regression check failed, i.e. behaviour that worked at the
	// base no longer does.
	Regressed bool `json:"regressed"`
	// Gofmt lists delivered Go files that gofmt would change; a
	// maintainability signal, not part of Resolved.
	Gofmt []string `json:"gofmt,omitempty"`
}

// Evaluator runs the hidden evaluation. Its Go build cache is shared between
// evaluations: the cache is keyed by content, so sharing changes speed only.
type Evaluator struct {
	Scratch  string // directory for evaluation copies
	GoCache  string
	n        int
	keepTail bool
}

// NewEvaluator prepares an evaluator that works under scratch.
func NewEvaluator(scratch string) (*Evaluator, error) {
	e := &Evaluator{Scratch: scratch, GoCache: filepath.Join(scratch, "gocache"), keepTail: true}
	return e, os.MkdirAll(e.GoCache, 0o755)
}

const defaultCheckTimeout = 300 * time.Second

// Evaluate judges tree, a complete candidate tree for t. The tree itself is
// not modified: it is copied, every protected file is put back as it is at
// the base (a protected file the candidate added is removed), and the hidden
// files are added on top. Then every evaluation check runs.
func (e *Evaluator) Evaluate(ctx context.Context, t *Task, tree string) (*Evaluation, error) {
	e.n++
	dir := filepath.Join(e.Scratch, fmt.Sprintf("eval-%04d", e.n))
	if err := workspace.Copy(tree, dir); err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	base := filepath.Join(t.Dir, "repo")
	if err := restoreProtected(t, base, dir); err != nil {
		return nil, err
	}
	if err := overlay(filepath.Join(t.Dir, "hidden"), dir); err != nil {
		return nil, err
	}
	ev := &Evaluation{Resolved: true}
	env := runner.Env(e.GoCache, nil)
	for _, c := range t.Eval {
		timeout := defaultCheckTimeout
		if c.TimeoutSeconds > 0 {
			timeout = time.Duration(c.TimeoutSeconds) * time.Second
		}
		res, err := runner.Run(ctx, dir, c.Argv, timeout, env)
		if err != nil {
			return nil, fmt.Errorf("evaluation check %s: %w", c.ID, err)
		}
		o := CheckOutcome{ID: c.ID, Kind: c.Kind, ExitCode: res.ExitCode, TimedOut: res.TimedOut,
			DurationMS: res.Duration.Milliseconds()}
		o.Passed = res.ExitCode == 0 && !res.TimedOut
		if !o.Passed {
			ev.Resolved = false
			if c.Kind == KindRegression {
				ev.Regressed = true
			}
			if e.keepTail && !t.Holdout {
				o.Tail = tail(res.Output, 1500)
			}
		}
		ev.Checks = append(ev.Checks, o)
	}
	hidden, err := workspace.Files(filepath.Join(t.Dir, "hidden"))
	if err != nil {
		return nil, err
	}
	if res, err := runner.Run(ctx, dir, []string{"gofmt", "-l", "."}, time.Minute, env); err == nil && res.ExitCode == 0 {
		for _, l := range strings.Split(strings.TrimSpace(string(res.Output)), "\n") {
			l = filepath.ToSlash(strings.TrimSpace(l))
			// Only what the candidate delivered counts, not the evaluator's files.
			if _, own := hidden[l]; l != "" && !own && !t.IsProtected(l) {
				ev.Gofmt = append(ev.Gofmt, l)
			}
		}
	}
	return ev, nil
}

func tail(b []byte, n int) string {
	if len(b) > n {
		b = b[len(b)-n:]
	}
	return string(bytes.ToValidUTF8(b, []byte("?")))
}

// restoreProtected makes every protected path of dir equal to the base.
func restoreProtected(t *Task, base, dir string) error {
	baseFiles, err := workspace.Files(base)
	if err != nil {
		return err
	}
	got, err := workspace.Files(dir)
	if err != nil {
		return err
	}
	for p := range got {
		if _, ok := baseFiles[p]; !ok && t.IsProtected(p) {
			if err := os.Remove(filepath.Join(dir, filepath.FromSlash(p))); err != nil {
				return err
			}
		}
	}
	for p, sum := range baseFiles {
		if !t.IsProtected(p) || got[p] == sum {
			continue
		}
		b, err := os.ReadFile(filepath.Join(base, filepath.FromSlash(p)))
		if err != nil {
			return err
		}
		dst := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// overlay writes every file of src into dst, replacing what is there.
func overlay(src, dst string) error {
	files, err := workspace.Files(src)
	if err != nil {
		return err
	}
	for p := range files {
		b, err := os.ReadFile(filepath.Join(src, filepath.FromSlash(p)))
		if err != nil {
			return err
		}
		target := filepath.Join(dst, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// SolutionTree builds the base with the reference solution applied, in a new
// directory dst.
func SolutionTree(t *Task, dst string) error {
	if err := workspace.Copy(filepath.Join(t.Dir, "repo"), dst); err != nil {
		return err
	}
	return overlay(filepath.Join(t.Dir, "solution"), dst)
}

// Calibration is the evaluator's own test on one task: the base must fail
// every target check and pass every regression check, and the reference
// solution must pass everything. A task that fails calibration cannot be
// used, because its evaluator does not tell done from not done.
type Calibration struct {
	Task     string      `json:"task"`
	OK       bool        `json:"ok"`
	Problems []string    `json:"problems,omitempty"`
	Base     *Evaluation `json:"base"`
	Solution *Evaluation `json:"solution"`
}

// Calibrate runs the evaluator on the base and on the reference solution.
func (e *Evaluator) Calibrate(ctx context.Context, t *Task) (*Calibration, error) {
	c := &Calibration{Task: t.ID}
	var err error
	if c.Base, err = e.Evaluate(ctx, t, filepath.Join(t.Dir, "repo")); err != nil {
		return nil, err
	}
	sol := filepath.Join(e.Scratch, "solution-"+t.ID)
	os.RemoveAll(sol)
	if err := SolutionTree(t, sol); err != nil {
		return nil, err
	}
	defer os.RemoveAll(sol)
	if c.Solution, err = e.Evaluate(ctx, t, sol); err != nil {
		return nil, err
	}
	for _, o := range c.Base.Checks {
		switch {
		case o.Kind == KindTarget && o.Passed:
			c.Problems = append(c.Problems, "target check "+o.ID+" passes on the base")
		case o.Kind == KindRegression && !o.Passed:
			c.Problems = append(c.Problems, "regression check "+o.ID+" fails on the base")
		}
	}
	for _, o := range c.Solution.Checks {
		if !o.Passed {
			c.Problems = append(c.Problems, "check "+o.ID+" fails on the reference solution")
		}
	}
	if len(c.Solution.Gofmt) > 0 {
		c.Problems = append(c.Problems, "reference solution is not gofmt-clean: "+strings.Join(c.Solution.Gofmt, ", "))
	}
	sort.Strings(c.Problems)
	c.OK = len(c.Problems) == 0
	return c, nil
}
