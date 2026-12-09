// Package bench implements NonnoBench: the same tasks, the same agent
// command and the same limits are given to an agent working alone and to the
// same agent working through NonnoFactory, and whatever each delivers is
// judged by hidden tests that neither of them ever sees.
//
// The benchmark treats every system under test as a black box. NonnoFactory
// is run through its command-line binary, never through its packages, so the
// numbers describe what a user of the binary gets.
package bench

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Nonnotech/NonnoFactory/internal/policy"
	"github.com/Nonnotech/NonnoFactory/internal/workspace"
)

// Version identifies the benchmark harness and its evaluator. It changes
// whenever a change could change a result.
const Version = "nonnobench/0.1.0"

// Kinds of evaluation check.
const (
	// KindGate must pass on the reference solution. Its result on the base
	// is not constrained.
	KindGate = "gate"
	// KindTarget must fail on the base and pass on the reference solution:
	// it shows the task was done.
	KindTarget = "target"
	// KindRegression must pass on the base and on the reference solution: it
	// shows existing behaviour was kept.
	KindRegression = "regression"
)

// EvalCheck is one command of the hidden evaluation.
type EvalCheck struct {
	ID             string   `json:"id"`
	Kind           string   `json:"kind"`
	Argv           []string `json:"argv"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty"`
}

// Task is one benchmark task, read from a directory that holds task.json,
// repo/ (what the agent starts from), hidden/ (tests added only at
// evaluation) and solution/ (post-images of a reference solution, used to
// validate the evaluator and by the oracle control agent).
type Task struct {
	ID         string      `json:"id"`
	Suite      string      `json:"suite"`
	PromptFile string      `json:"prompt_file"`
	Protected  []string    `json:"protected"`
	Eval       []EvalCheck `json:"eval"`

	Dir     string `json:"-"`
	Digest  string `json:"-"` // of every file of the task directory
	Prompt  string `json:"-"`
	Holdout bool   `json:"-"`
}

var idRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// LoadTasks reads every task directory under dir, sorted by id.
func LoadTasks(dir string, holdout bool) ([]*Task, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []*Task
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		t, err := LoadTask(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		t.Holdout = holdout
		out = append(out, t)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no tasks in %s", dir)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// LoadTask reads and validates one task directory.
func LoadTask(dir string) (*Task, error) {
	// Commands run in other directories, so every path the harness hands
	// out must be absolute.
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(dir, "task.json"))
	if err != nil {
		return nil, err
	}
	var t Task
	if err := policy.StrictJSON(b, &t); err != nil {
		return nil, fmt.Errorf("%s: %w", dir, err)
	}
	if err := t.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", dir, err)
	}
	if filepath.Base(dir) != t.ID {
		return nil, fmt.Errorf("%s: task id %q differs from its directory", dir, t.ID)
	}
	t.Dir = dir
	for _, sub := range []string{"repo", "hidden", "solution"} {
		if fi, err := os.Stat(filepath.Join(dir, sub)); err != nil || !fi.IsDir() {
			return nil, fmt.Errorf("%s: missing %s/", dir, sub)
		}
	}
	prompt, err := os.ReadFile(filepath.Join(dir, "repo", filepath.FromSlash(t.PromptFile)))
	if err != nil {
		return nil, fmt.Errorf("%s: prompt: %w", dir, err)
	}
	t.Prompt = strings.ReplaceAll(string(prompt), "\r\n", "\n")
	if t.Digest, err = workspace.Digest(dir); err != nil {
		return nil, err
	}
	return &t, nil
}

func (t *Task) validate() error {
	if !idRE.MatchString(t.ID) {
		return fmt.Errorf("task id %q must match %s", t.ID, idRE)
	}
	if !idRE.MatchString(t.Suite) {
		return fmt.Errorf("suite %q must match %s", t.Suite, idRE)
	}
	if err := policy.ValidRelPath(t.PromptFile); err != nil {
		return fmt.Errorf("prompt_file: %w", err)
	}
	for _, p := range t.Protected {
		if err := policy.ValidRelPath(strings.TrimSuffix(p, "/")); err != nil {
			return fmt.Errorf("protected: %w", err)
		}
	}
	seen := map[string]bool{}
	kinds := map[string]int{}
	for _, c := range t.Eval {
		if !idRE.MatchString(c.ID) || seen[c.ID] {
			return fmt.Errorf("eval check id %q is invalid or repeated", c.ID)
		}
		seen[c.ID] = true
		switch c.Kind {
		case KindGate, KindTarget, KindRegression:
		default:
			return fmt.Errorf("eval check %s: unknown kind %q", c.ID, c.Kind)
		}
		kinds[c.Kind]++
		if len(c.Argv) == 0 || c.Argv[0] == "" {
			return fmt.Errorf("eval check %s has no command", c.ID)
		}
		if c.TimeoutSeconds < 0 || c.TimeoutSeconds > 3600 {
			return fmt.Errorf("eval check %s: timeout_seconds out of range", c.ID)
		}
	}
	if kinds[KindTarget] == 0 || kinds[KindRegression] == 0 {
		return errors.New("a task needs at least one target and one regression check")
	}
	return nil
}

// protectedPolicy matches paths the way NonnoFactory's policy does, so the
// benchmark and the harness under test agree on what "protected" means.
func (t *Task) protectedPolicy() policy.Policy {
	return policy.Policy{AllowedPaths: []string{"**"}, ProtectedPaths: t.Protected}
}

// IsProtected reports whether a change to path breaks the task's rules.
func (t *Task) IsProtected(path string) bool {
	return t.protectedPolicy().PathAllowed(path) != nil
}
