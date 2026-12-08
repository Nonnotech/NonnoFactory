package evolve

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Nonnotech/NonnoFactory/internal/fixture"
	"github.com/Nonnotech/NonnoFactory/internal/policy"
)

// Paths of the evaluation material inside the repository. They are read
// from a trusted revision, never from the candidate.
const (
	CorpusFile = "evolution/corpus/regression.json"
	PolicyFile = "evolution/policy.json"
)

// Step is one action of a case. A case can only drive the binary under
// test, run git on its own scratch repository and edit files in its own
// scratch directory.
type Step struct {
	// Op is one of:
	//   nf       run the binary under test with Args; ExpectExit is required
	//   git      run git on the scratch repository with Args
	//   write    write Content to Path
	//   append   append Content to Path
	//   replace  replace Old with Content in Path; Old must occur once
	//   fix      write the fixture's recorded fix into the scratch repository
	//   bundles  require exactly Count bundles in the output directory
	Op         string   `json:"op"`
	Args       []string `json:"args,omitempty"`
	Path       string   `json:"path,omitempty"`
	Content    string   `json:"content,omitempty"`
	Old        string   `json:"old,omitempty"`
	ExpectExit *int     `json:"expect_exit,omitempty"`
	Count      *int     `json:"count,omitempty"`
}

// Case is one workload with a known right answer.
type Case struct {
	ID    string `json:"id"`
	Gap   string `json:"gap,omitempty"` // the capability gap or finding it guards
	Title string `json:"title"`
	Steps []Step `json:"steps"`
}

// Corpus is a set of cases.
type Corpus struct {
	Cases []Case `json:"cases"`
}

// Policy decides what an experiment's measurements mean. It is versioned
// and, like the corpus, read from a trusted revision.
type Policy struct {
	Version int `json:"version"`
	// ProtectedPaths are the evaluator and its material. A candidate that
	// changes any of them is never eligible on its own measurements.
	ProtectedPaths []string `json:"protected_paths"`
	// MinImprovedCases is how many cases the candidate must pass that the
	// baseline does not.
	MinImprovedCases int `json:"min_improved_cases"`
	// MaxSlowdown bounds candidate runtime over baseline runtime, measured
	// on the cases both pass.
	MaxSlowdown float64 `json:"max_slowdown"`
}

// ParseCorpus reads a corpus strictly and validates it.
func ParseCorpus(b []byte) (Corpus, error) {
	var c Corpus
	if err := policy.StrictJSON(b, &c); err != nil {
		return c, fmt.Errorf("corpus: %w", err)
	}
	if len(c.Cases) == 0 {
		return c, errors.New("corpus: no cases")
	}
	seen := map[string]bool{}
	for _, cs := range c.Cases {
		if cs.ID == "" || seen[cs.ID] {
			return c, fmt.Errorf("corpus: case id %q is empty or repeated", cs.ID)
		}
		seen[cs.ID] = true
		if len(cs.Steps) == 0 {
			return c, fmt.Errorf("corpus: case %s has no steps", cs.ID)
		}
		for i, st := range cs.Steps {
			switch st.Op {
			case "nf":
				if st.ExpectExit == nil || len(st.Args) == 0 {
					return c, fmt.Errorf("corpus: case %s step %d: nf needs args and expect_exit", cs.ID, i+1)
				}
			case "git":
				if len(st.Args) == 0 {
					return c, fmt.Errorf("corpus: case %s step %d: git needs args", cs.ID, i+1)
				}
			case "write", "append", "replace":
				if st.Path == "" {
					return c, fmt.Errorf("corpus: case %s step %d: %s needs a path", cs.ID, i+1, st.Op)
				}
			case "fix":
			case "bundles":
				if st.Count == nil {
					return c, fmt.Errorf("corpus: case %s step %d: bundles needs count", cs.ID, i+1)
				}
			default:
				return c, fmt.Errorf("corpus: case %s step %d: unknown op %q", cs.ID, i+1, st.Op)
			}
		}
	}
	return c, nil
}

// ParsePolicy reads an evolution policy strictly and validates it.
func ParsePolicy(b []byte) (Policy, error) {
	var p Policy
	if err := policy.StrictJSON(b, &p); err != nil {
		return p, fmt.Errorf("evolution policy: %w", err)
	}
	if p.Version < 1 || p.MinImprovedCases < 1 || p.MaxSlowdown < 1 || len(p.ProtectedPaths) == 0 {
		return p, errors.New("evolution policy: version and min_improved_cases must be at least 1, max_slowdown at least 1.0, and protected_paths non-empty")
	}
	return p, nil
}

// stepTimeout bounds one step of a case.
const stepTimeout = 5 * time.Minute

// scratch is the private directory tree of one execution of one case.
type scratch struct {
	root, repo, out, home string
	bin                   string
	key                   string
}

func newScratch(bin string) (*scratch, error) {
	root, err := os.MkdirTemp("", "nonnofactory-evolve-case-")
	if err != nil {
		return nil, err
	}
	s := &scratch{root: root, repo: filepath.Join(root, "repo"), out: filepath.Join(root, "out"),
		home: filepath.Join(root, "home"), bin: bin}
	return s, nil
}

func (s *scratch) env() []string {
	return append(os.Environ(), "NONNOFACTORY_HOME="+s.home)
}

func (s *scratch) bundles() []string {
	entries, _ := os.ReadDir(s.out)
	var out []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasSuffix(e.Name(), ".partial") {
			out = append(out, filepath.Join(s.out, e.Name()))
		}
	}
	return out
}

// expand replaces the placeholders a case may use.
func (s *scratch) expand(ctx context.Context, v string) (string, error) {
	if strings.Contains(v, "{bundle}") {
		b := s.bundles()
		if len(b) != 1 {
			return "", fmt.Errorf("{bundle} needs exactly one bundle, found %d", len(b))
		}
		v = strings.ReplaceAll(v, "{bundle}", b[0])
	}
	if strings.Contains(v, "{key}") {
		if s.key == "" {
			cmd := exec.CommandContext(ctx, s.bin, "key")
			cmd.Env = s.env()
			out, err := cmd.Output()
			if err != nil {
				return "", fmt.Errorf("{key}: %w", err)
			}
			s.key = strings.TrimSpace(string(out))
		}
		v = strings.ReplaceAll(v, "{key}", s.key)
	}
	v = strings.ReplaceAll(v, "{repo}", s.repo)
	v = strings.ReplaceAll(v, "{out}", s.out)
	return v, nil
}

// inside resolves a case path and refuses anything outside the scratch root.
func (s *scratch) inside(ctx context.Context, p string) (string, error) {
	p, err := s.expand(ctx, p)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(s.root, filepath.FromSlash(p))
	}
	p = filepath.Clean(p)
	rel, err := filepath.Rel(s.root, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("path %q is outside the case directory", p)
	}
	return p, nil
}

// runCase executes one case against bin once. It returns "" when every step
// behaved as the case requires, otherwise a short description of the first
// step that did not. An error means the case could not be judged at all.
func runCase(ctx context.Context, bin string, c Case) (string, error) {
	s, err := newScratch(bin)
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(s.root)
	for i, st := range c.Steps {
		where := fmt.Sprintf("step %d (%s)", i+1, st.Op)
		switch st.Op {
		case "nf", "git":
			args := make([]string, 0, len(st.Args)+10)
			name := s.bin
			if st.Op == "git" {
				name = "git"
				args = append(args, "-C", s.repo, "-c", "user.name=evolve", "-c", "user.email=evolve@nonnofactory.invalid",
					"-c", "commit.gpgsign=false", "-c", "core.autocrlf=false")
			}
			for _, a := range st.Args {
				a, err := s.expand(ctx, a)
				if err != nil {
					return where + ": " + err.Error(), nil
				}
				args = append(args, a)
			}
			sctx, cancel := context.WithTimeout(ctx, stepTimeout)
			cmd := exec.CommandContext(sctx, name, args...)
			cmd.Dir, cmd.Env = s.root, s.env()
			cmd.WaitDelay = 5 * time.Second
			runErr := cmd.Run()
			timedOut := sctx.Err() != nil
			cancel()
			if err := ctx.Err(); err != nil {
				return "", err // the experiment's budget ran out: not a result
			}
			if timedOut {
				return where + ": timed out", nil
			}
			code := 0
			var exit *exec.ExitError
			if errors.As(runErr, &exit) {
				code = exit.ExitCode()
			} else if runErr != nil {
				return "", fmt.Errorf("%s: %w", where, runErr)
			}
			want := 0
			if st.ExpectExit != nil {
				want = *st.ExpectExit
			}
			if code != want {
				return fmt.Sprintf("%s %s: exit %d, want %d", where, st.Args[0], code, want), nil
			}
		case "write", "append", "replace":
			p, err := s.inside(ctx, st.Path)
			if err != nil {
				return where + ": " + err.Error(), nil
			}
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return "", err
			}
			old, readErr := os.ReadFile(p)
			content := []byte(st.Content)
			switch st.Op {
			case "append":
				if readErr != nil {
					return where + ": file does not exist", nil
				}
				content = append(old, content...)
			case "replace":
				if readErr != nil || strings.Count(string(old), st.Old) != 1 {
					return where + ": text to replace does not occur exactly once", nil
				}
				content = []byte(strings.Replace(string(old), st.Old, st.Content, 1))
			}
			if err := os.WriteFile(p, content, 0o644); err != nil {
				return "", err
			}
		case "fix":
			fx, err := fixture.Get("slugify")
			if err != nil {
				return "", err
			}
			if err := fx.Adapter().Propose(ctx, fx.Task, s.repo); err != nil {
				return "", err
			}
		case "bundles":
			if got := len(s.bundles()); got != *st.Count {
				return fmt.Sprintf("%s: %d bundles, want %d", where, got, *st.Count), nil
			}
		}
	}
	return "", nil
}

func exeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}
