// Package factory runs the product flow end to end:
// snapshot, base checks, untrusted proposal, scope gate, frozen candidate,
// independent checks, signed evidence.
package factory

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"time"

	"github.com/Nonnotech/NonnoFactory/internal/adapter"
	"github.com/Nonnotech/NonnoFactory/internal/evidence"
	"github.com/Nonnotech/NonnoFactory/internal/fixture"
	"github.com/Nonnotech/NonnoFactory/internal/policy"
	"github.com/Nonnotech/NonnoFactory/internal/runner"
	"github.com/Nonnotech/NonnoFactory/internal/workspace"
)

// Isolation names the isolation level recorded in evidence.
const Isolation = "tempdir-copy"

// ErrScope is returned when a proposal touches a path policy does not allow.
var ErrScope = errors.New("proposal rejected by scope policy")

// Options configures one run on a fixture.
type Options struct {
	Fixture fixture.Fixture
	Adapter adapter.Adapter // nil: the fixture's recorded adapter
	OutDir  string          // bundles are written to OutDir/<run id>
	Key     ed25519.PrivateKey
	Version string
	Log     io.Writer
	// CacheDir is the build cache for checks. Empty means a fresh cache per
	// run, which is the safe default: a shared cache lets one run influence
	// the next.
	CacheDir string
}

// Result describes a finished run.
type Result struct {
	RunID     string
	BundleDir string
	KeyID     string
	Manifest  *evidence.Manifest
}

type checked struct {
	results []evidence.CheckResult
	logs    map[string][]byte
}

// verifyTree runs the policy checks on a fresh copy of src. The copy must
// have exactly the expected tree digest, so a result can never be attributed
// to a tree it did not run on.
func verifyTree(ctx context.Context, work, cache, src, tree, phase string, pol policy.Policy, log io.Writer) (checked, error) {
	out := checked{logs: map[string][]byte{}}
	dir := filepath.Join(work, "verify-"+phase)
	if err := workspace.Copy(src, dir); err != nil {
		return out, err
	}
	got, err := workspace.Digest(dir)
	if err != nil {
		return out, err
	}
	if got != tree {
		return out, fmt.Errorf("%s snapshot is %s, expected %s", phase, got, tree)
	}
	if cache == "" {
		cache = filepath.Join(work, "cache")
	}
	env := runner.Env(cache)
	for _, c := range pol.Checks {
		res, err := runner.Run(ctx, dir, c.Argv, time.Duration(c.TimeoutSeconds)*time.Second, env)
		if err != nil {
			return out, err
		}
		logPath := fmt.Sprintf("checks/%s-%s.log", phase, c.ID)
		out.logs[logPath] = res.Output
		r := evidence.CheckResult{
			ID: c.ID, Phase: phase, Tree: tree, Argv: c.Argv,
			ExitCode: res.ExitCode, TimedOut: res.TimedOut,
			DurationMS: res.Duration.Milliseconds(),
			Log:        logPath, LogTruncated: res.Truncated,
		}
		out.results = append(out.results, r)
		state := "PASS"
		if !r.Passed() {
			state = fmt.Sprintf("FAIL (exit %d)", r.ExitCode)
			if r.TimedOut {
				state = "FAIL (timeout)"
			}
		}
		fmt.Fprintf(log, "  %-9s check %-6s %s  %dms\n", phase, c.ID, state, r.DurationMS)
	}
	return out, nil
}

func allPassed(rs []evidence.CheckResult) bool {
	for _, r := range rs {
		if !r.Passed() {
			return false
		}
	}
	return len(rs) > 0
}

func newRunID() string {
	b := make([]byte, 3)
	rand.Read(b)
	return time.Now().UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(b)
}

// diffTrees lists the changes from base to cand.
func diffTrees(base, cand map[string]string) []evidence.Change {
	var out []evidence.Change
	for p, h := range cand {
		switch old, ok := base[p]; {
		case !ok:
			out = append(out, evidence.Change{Path: p, Status: "added", SHA256: h})
		case old != h:
			out = append(out, evidence.Change{Path: p, Status: "modified", SHA256: h})
		}
	}
	for p := range base {
		if _, ok := cand[p]; !ok {
			out = append(out, evidence.Change{Path: p, Status: "deleted"})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

func readOrEmpty(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}

// Run executes the flow for one fixture task and writes an evidence bundle.
// A bundle is written for a failed verification too, with verdict "failed".
// No bundle is written when the proposal violates scope.
func Run(ctx context.Context, o Options) (*Result, error) {
	if o.Log == nil {
		o.Log = io.Discard
	}
	fx := o.Fixture
	ad := o.Adapter
	if ad == nil {
		ad = fx.Adapter()
	}
	work, err := os.MkdirTemp("", "nonnofactory-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)

	// 1. Snapshot the pinned base.
	baseDir := filepath.Join(work, "base")
	if err := fx.Materialize(baseDir); err != nil {
		return nil, err
	}
	baseFiles, err := workspace.Files(baseDir)
	if err != nil {
		return nil, err
	}
	baseTree := workspace.DigestOf(baseFiles)
	if baseTree != fx.BaseTree {
		return nil, fmt.Errorf("fixture %s is %s, pinned as %s", fx.ID, baseTree, fx.BaseTree)
	}
	fmt.Fprintf(o.Log, "task      %s\nbase      %s\n", fx.Task.Title, baseTree)

	// 2. Base checks: the task must reproduce as a real failure.
	base, err := verifyTree(ctx, work, o.CacheDir, baseDir, baseTree, evidence.PhaseBase, fx.Policy, o.Log)
	if err != nil {
		return nil, err
	}
	red := false
	for _, r := range base.results {
		if r.ExitCode != 0 && !r.TimedOut {
			red = true
		}
	}
	if !red {
		return nil, errors.New("base checks did not fail: the task does not reproduce")
	}

	// 3. Untrusted proposal in its own copy.
	workerDir := filepath.Join(work, "worker")
	if err := workspace.Copy(baseDir, workerDir); err != nil {
		return nil, err
	}
	info := ad.Info()
	fmt.Fprintf(o.Log, "adapter   %s (%s)\n", info.Name, info.Kind)
	if err := ad.Propose(ctx, fx.Task, workerDir); err != nil {
		return nil, fmt.Errorf("adapter: %w", err)
	}

	// 4. Scope gate.
	workerFiles, err := workspace.Files(workerDir)
	if err != nil {
		return nil, err
	}
	changes := diffTrees(baseFiles, workerFiles)
	if len(changes) == 0 {
		return nil, errors.New("adapter proposed no change")
	}
	for _, c := range changes {
		if err := fx.Policy.PathAllowed(c.Path); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrScope, err)
		}
	}

	// 5. Freeze the candidate. The worker directory is not used again.
	candDir := filepath.Join(work, "candidate")
	if err := workspace.Copy(workerDir, candDir); err != nil {
		return nil, err
	}
	candTree, err := workspace.Digest(candDir)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(o.Log, "candidate %s\n", candTree)

	// 6. Independent checks on the frozen candidate.
	cand, err := verifyTree(ctx, work, o.CacheDir, candDir, candTree, evidence.PhaseCandidate, fx.Policy, o.Log)
	if err != nil {
		return nil, err
	}

	// 7. Evidence.
	files := map[string][]byte{}
	var diff string
	for _, c := range changes {
		before := readOrEmpty(filepath.Join(baseDir, filepath.FromSlash(c.Path)))
		after := ""
		if c.Status != "deleted" {
			b, err := os.ReadFile(filepath.Join(candDir, filepath.FromSlash(c.Path)))
			if err != nil {
				return nil, err
			}
			files["files/"+c.Path] = b
			after = string(b)
		}
		diff += evidence.UnifiedDiff(c.Path, before, after)
	}
	files["change.diff"] = []byte(diff)
	for p, b := range base.logs {
		files[p] = b
	}
	for p, b := range cand.logs {
		files[p] = b
	}

	class := evidence.ClassLive
	if info.Kind == adapter.KindFixture {
		class = evidence.ClassFixture
	}
	verdict := evidence.VerdictFailed
	if allPassed(cand.results) {
		verdict = evidence.VerdictVerified
	}
	m := &evidence.Manifest{
		Schema:          evidence.Schema,
		RunID:           newRunID(),
		CreatedAt:       time.Now().UTC().Format(time.RFC3339),
		Tool:            evidence.Tool{Name: "nonnofactory", Version: o.Version},
		EvidenceClass:   class,
		Task:            evidence.Task{ID: fx.Task.ID, Title: fx.Task.Title},
		Source:          evidence.Source{Kind: "fixture", ID: fx.ID, BaseTree: baseTree},
		Adapter:         info,
		Policy:          fx.Policy,
		Candidate:       evidence.Candidate{Tree: candTree, Changes: changes},
		Checks:          append(base.results, cand.results...),
		RegressionProof: true,
		Environment: evidence.Environment{
			OS: runtime.GOOS, Arch: runtime.GOARCH, Runtime: runtime.Version(), Isolation: Isolation,
		},
		Verdict: verdict,
	}
	bundle := filepath.Join(o.OutDir, m.RunID)
	if err := evidence.Write(bundle, m, files, o.Key); err != nil {
		return nil, err
	}
	fmt.Fprintf(o.Log, "verdict   %s (%s evidence)\n", verdict, class)
	return &Result{
		RunID: m.RunID, BundleDir: bundle, Manifest: m,
		KeyID: evidence.KeyID(o.Key.Public().(ed25519.PublicKey)),
	}, nil
}

// Replay rebuilds the candidate of an already verified bundle from the
// trusted local fixture and re-runs the checks. Commands come from the local
// policy, never from the bundle.
func Replay(ctx context.Context, bundleDir string, m *evidence.Manifest, log io.Writer) error {
	if log == nil {
		log = io.Discard
	}
	if m.Source.Kind != "fixture" {
		return fmt.Errorf("replay supports fixture sources only, got %q", m.Source.Kind)
	}
	fx, err := fixture.Get(m.Source.ID)
	if err != nil {
		return err
	}
	if fx.Policy.Digest != m.Policy.Digest {
		return errors.New("bundle policy differs from the trusted local policy")
	}
	if fx.BaseTree != m.Source.BaseTree {
		return errors.New("bundle base differs from the pinned local fixture")
	}
	work, err := os.MkdirTemp("", "nonnofactory-replay-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	dir := filepath.Join(work, "rebuilt")
	if err := fx.Materialize(dir); err != nil {
		return err
	}
	for _, c := range m.Candidate.Changes {
		if err := fx.Policy.PathAllowed(c.Path); err != nil {
			return err
		}
		target := filepath.Join(dir, filepath.FromSlash(c.Path))
		if c.Status == "deleted" {
			if err := os.Remove(target); err != nil {
				return err
			}
			continue
		}
		b, err := os.ReadFile(filepath.Join(bundleDir, "files", filepath.FromSlash(c.Path)))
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
	tree, err := workspace.Digest(dir)
	if err != nil {
		return err
	}
	if tree != m.Candidate.Tree {
		return fmt.Errorf("rebuilt candidate is %s, bundle claims %s", tree, m.Candidate.Tree)
	}
	got, err := verifyTree(ctx, work, "", dir, tree, evidence.PhaseCandidate, fx.Policy, log)
	if err != nil {
		return err
	}
	if passed := allPassed(got.results); passed != (m.Verdict == evidence.VerdictVerified) {
		return fmt.Errorf("replay disagrees with the bundle: checks passed=%v, verdict=%s", passed, m.Verdict)
	}
	return nil
}
