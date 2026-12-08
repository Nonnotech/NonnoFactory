// Package factory runs the product flow end to end:
// snapshot, base checks, untrusted proposal, scope gate, frozen candidate,
// independent checks, signed evidence.
package factory

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"time"

	"github.com/Nonnotech/NonnoFactory/internal/adapter"
	"github.com/Nonnotech/NonnoFactory/internal/evidence"
	"github.com/Nonnotech/NonnoFactory/internal/fixture"
	"github.com/Nonnotech/NonnoFactory/internal/gitsrc"
	"github.com/Nonnotech/NonnoFactory/internal/policy"
	"github.com/Nonnotech/NonnoFactory/internal/runlog"
	"github.com/Nonnotech/NonnoFactory/internal/runner"
	"github.com/Nonnotech/NonnoFactory/internal/workspace"
)

// ErrScope is returned when a proposal touches a path policy does not allow.
var ErrScope = errors.New("proposal rejected by scope policy")

// Common holds the settings shared by every kind of run.
type Common struct {
	OutDir    string // bundles are written to OutDir/<run id>
	Key       ed25519.PrivateKey
	Version   string
	Log       io.Writer
	Isolation string // evidence.IsolationProcess (default) or IsolationContainer
	// CacheDir is the build cache for host-process checks. Empty means a
	// fresh cache per run, which is the safe default: a shared cache lets one
	// run influence the next.
	CacheDir string
	// Journal, when set, durably records the status of the run.
	Journal *runlog.Journal
}

// Options configures one run on a built-in fixture.
type Options struct {
	Common
	Fixture fixture.Fixture
	Adapter adapter.Adapter // nil: the fixture's recorded adapter
}

// AttestOptions configures a run on two commits of a local Git repository.
type AttestOptions struct {
	Common
	Repo       string
	Base       string // revision of the reviewed base
	Candidate  string // revision of the change under review
	PolicyFile string // empty: nonnofactory.json as of the base commit
	Title      string // empty: subject of the candidate commit
}

// Result describes a finished run.
type Result struct {
	RunID     string
	BundleDir string
	KeyID     string
	Manifest  *evidence.Manifest
}

// job is the common shape of a run once its inputs are resolved.
type job struct {
	Common
	kind            string
	task            evidence.Task
	source          evidence.Source
	candidateCommit string
	policy          policy.Policy
	base            func(dst string) error
	adapter         adapter.Adapter
	pinnedBase      string // when set, the base tree must have this digest
	requireRed      bool
}

// workerReport is what an adapter that ran a process can say about it.
type workerReport struct {
	log      []byte
	secrets  []string
	duration time.Duration
}

type checked struct {
	results []evidence.CheckResult
	logs    map[string][]byte
}

// redact removes host-specific paths from captured output so that evidence
// can be shared without disclosing the layout of the machine it ran on.
func redactPaths(out []byte, replacements ...[2]string) []byte {
	for _, r := range replacements {
		if r[0] == "" {
			continue
		}
		for _, form := range []string{r[0], filepath.ToSlash(r[0])} {
			out = bytes.ReplaceAll(out, []byte(form), []byte(r[1]))
		}
	}
	return out
}

func runCheck(ctx context.Context, c Common, pol policy.Policy, check policy.Check, dir, cache string) (runner.Result, error) {
	timeout := time.Duration(check.TimeoutSeconds) * time.Second
	if c.Isolation == evidence.IsolationContainer {
		if pol.Image == "" {
			return runner.Result{}, errors.New("container isolation needs an image in the policy")
		}
		return runner.RunContainer(ctx, dir, check.Argv, timeout, runner.Container{
			Image: pol.Image, Network: pol.Network, Env: pol.Env,
		})
	}
	return runner.Run(ctx, dir, check.Argv, timeout, runner.Env(cache, pol.Env))
}

// verifyTree runs the policy checks on a fresh copy of src. The copy must
// have exactly the expected tree digest, so a result can never be attributed
// to a tree it did not run on.
func verifyTree(ctx context.Context, c Common, work, src, tree, phase string, pol policy.Policy) (checked, error) {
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
	cache := c.CacheDir
	if cache == "" {
		cache = filepath.Join(work, "cache")
	}
	home, _ := os.UserHomeDir()
	for _, check := range pol.Checks {
		res, err := runCheck(ctx, c, pol, check, dir, cache)
		if err != nil {
			return out, err
		}
		if err := ctx.Err(); err != nil && !res.TimedOut {
			return out, err // interrupted by the operator: not a check result
		}
		logPath := fmt.Sprintf("checks/%s-%s.log", phase, check.ID)
		out.logs[logPath] = storedLog(res.Output, nil,
			[2]string{dir, "<workdir>"}, [2]string{work, "<run>"}, [2]string{cache, "<cache>"},
			[2]string{os.TempDir(), "<tmp>"}, [2]string{home, "<home>"})
		r := evidence.CheckResult{
			ID: check.ID, Phase: phase, Tree: tree, Argv: check.Argv,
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
		fmt.Fprintf(c.Log, "  %-9s check %-8s %s  %dms\n", phase, check.ID, state, r.DurationMS)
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
	out := []evidence.Change{}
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

func (c *Common) defaults() error {
	if c.Log == nil {
		c.Log = io.Discard
	}
	switch c.Isolation {
	case "":
		c.Isolation = evidence.IsolationProcess
	case evidence.IsolationProcess, evidence.IsolationContainer:
	default:
		return fmt.Errorf("unknown isolation %q", c.Isolation)
	}
	return nil
}

// Run executes the flow for one fixture task and writes an evidence bundle.
func Run(ctx context.Context, o Options) (*Result, error) {
	fx := o.Fixture
	ad := o.Adapter
	if ad == nil {
		ad = fx.Adapter()
	}
	return run(ctx, job{
		Common:     o.Common,
		kind:       "demo",
		task:       evidence.Task{ID: fx.Task.ID, Title: fx.Task.Title},
		source:     evidence.Source{Kind: "fixture", ID: fx.ID},
		policy:     fx.Policy,
		base:       fx.Materialize,
		adapter:    ad,
		pinnedBase: fx.BaseTree,
		requireRed: true,
	})
}

// commitAdapter presents an existing commit as the proposal. Whoever wrote
// it, a person or an agent, is outside this process and untrusted.
type commitAdapter struct{ repo, sha string }

func (a commitAdapter) Info() adapter.Info {
	return adapter.Info{Name: "git-commit", Kind: "external"}
}

func (a commitAdapter) Propose(ctx context.Context, _ adapter.Task, dir string) error {
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return gitsrc.Export(ctx, a.repo, a.sha, dir)
}

// resolvePolicy loads the trusted policy for a repository run: an explicit
// file chosen by the operator, or nonnofactory.json as of the base commit.
// It never reads the candidate. A policy that lives in the repository is
// protected from the candidate.
func resolvePolicy(ctx context.Context, repo, baseSHA, file string) (policy.Policy, error) {
	if file != "" {
		b, err := os.ReadFile(file)
		if err != nil {
			return policy.Policy{}, err
		}
		return policy.Parse(b)
	}
	b, err := gitsrc.ReadFile(ctx, repo, baseSHA, policy.FileName)
	if err != nil {
		return policy.Policy{}, fmt.Errorf("no %s in the base commit; add one or pass --policy", policy.FileName)
	}
	p, err := policy.Parse(b)
	if err != nil {
		return policy.Policy{}, err
	}
	return p.Protecting(policy.FileName), nil
}

// Attest runs the flow on two commits of a local repository: the checks run
// on the base and on the candidate, the difference is held to the policy
// scope, and the result is written as evidence about the candidate commit.
func Attest(ctx context.Context, o AttestOptions) (*Result, error) {
	baseSHA, err := gitsrc.Resolve(ctx, o.Repo, o.Base)
	if err != nil {
		return nil, err
	}
	candSHA, err := gitsrc.Resolve(ctx, o.Repo, o.Candidate)
	if err != nil {
		return nil, err
	}
	if baseSHA == candSHA {
		return nil, errors.New("base and candidate are the same commit")
	}
	pol, err := resolvePolicy(ctx, o.Repo, baseSHA, o.PolicyFile)
	if err != nil {
		return nil, err
	}
	title := o.Title
	if title == "" {
		if title, err = gitsrc.Subject(ctx, o.Repo, candSHA); err != nil {
			return nil, err
		}
	}
	return run(ctx, job{
		Common:          o.Common,
		kind:            "attest",
		task:            evidence.Task{ID: candSHA[:12], Title: title},
		source:          evidence.Source{Kind: "git", GitCommit: baseSHA},
		candidateCommit: candSHA,
		policy:          pol,
		base:            func(dst string) error { return gitsrc.Export(ctx, o.Repo, baseSHA, dst) },
		adapter:         commitAdapter{o.Repo, candSHA},
	})
}

// run executes the flow. A bundle is written for a failed verification too,
// with verdict "failed". No bundle is written when the proposal violates
// scope or the run is interrupted.
func run(ctx context.Context, j job) (*Result, error) {
	if err := j.defaults(); err != nil {
		return nil, err
	}
	runID := newRunID()
	h, err := j.Journal.Begin(runID, j.kind, j.task.Title)
	if err != nil {
		return nil, err
	}
	res, err := execute(ctx, j, runID)
	switch {
	case err == nil && res.Manifest.Verdict == evidence.VerdictVerified:
		h.Finish(runlog.StatusVerified, res.BundleDir, nil)
	case err == nil:
		h.Finish(runlog.StatusFailed, res.BundleDir, nil)
	case errors.Is(err, ErrScope):
		h.Finish(runlog.StatusRejected, "", err)
	case ctx.Err() != nil:
		h.Finish(runlog.StatusCancelled, "", ctx.Err())
	default:
		h.Finish(runlog.StatusError, "", err)
	}
	return res, err
}

func execute(ctx context.Context, j job, runID string) (*Result, error) {
	work, err := os.MkdirTemp("", "nonnofactory-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)

	// 1. Snapshot the base.
	baseDir := filepath.Join(work, "base")
	if err := j.base(baseDir); err != nil {
		return nil, err
	}
	baseFiles, err := workspace.Files(baseDir)
	if err != nil {
		return nil, err
	}
	baseTree := workspace.DigestOf(baseFiles)
	if j.pinnedBase != "" && baseTree != j.pinnedBase {
		return nil, fmt.Errorf("base is %s, pinned as %s", baseTree, j.pinnedBase)
	}
	j.source.BaseTree = baseTree
	fmt.Fprintf(j.Log, "task      %s\nbase      %s\n", j.task.Title, baseTree)

	// 2. Base checks.
	base, err := verifyTree(ctx, j.Common, work, baseDir, baseTree, evidence.PhaseBase, j.policy)
	if err != nil {
		return nil, err
	}
	red := false
	for _, r := range base.results {
		if r.ExitCode != 0 && !r.TimedOut {
			red = true
		}
	}
	if j.requireRed && !red {
		return nil, errors.New("base checks did not fail: the task does not reproduce")
	}

	// 3. Untrusted proposal in its own copy.
	workerDir := filepath.Join(work, "worker")
	if err := workspace.Copy(baseDir, workerDir); err != nil {
		return nil, err
	}
	info := j.adapter.Info()
	fmt.Fprintf(j.Log, "adapter   %s (%s)\n", info.Name, info.Kind)
	proposeErr := j.adapter.Propose(ctx, adapter.Task{ID: j.task.ID, Title: j.task.Title}, workerDir)
	var workerLog []byte
	var worker *evidence.Worker
	if l, ok := j.adapter.(interface{ Report() workerReport }); ok {
		rep := l.Report()
		home, _ := os.UserHomeDir()
		workerLog = storedLog(rep.log, rep.secrets, [2]string{workerDir, "<workdir>"}, [2]string{work, "<run>"},
			[2]string{os.TempDir(), "<tmp>"}, [2]string{home, "<home>"})
		worker = &evidence.Worker{DurationMS: rep.duration.Milliseconds(), Log: "worker.log"}
		fmt.Fprintf(j.Log, "worker    finished in %s\n", rep.duration.Round(time.Millisecond))
	}
	if proposeErr != nil {
		if len(workerLog) > 0 {
			tail := workerLog
			if len(tail) > 2000 {
				tail = tail[len(tail)-2000:]
			}
			return nil, fmt.Errorf("adapter: %w\n%s", proposeErr, tail)
		}
		return nil, fmt.Errorf("adapter: %w", proposeErr)
	}
	// The worker ran with access to this machine. Make sure it left the base
	// snapshot alone before anything is derived from it.
	if after, err := workspace.Digest(baseDir); err != nil || after != baseTree {
		return nil, errors.New("the base snapshot changed while the worker ran")
	}

	// 4. Scope gate.
	workerFiles, err := workspace.Files(workerDir)
	if err != nil {
		return nil, err
	}
	changes := diffTrees(baseFiles, workerFiles)
	if len(changes) == 0 {
		return nil, errors.New("the proposal changes nothing")
	}
	for _, c := range changes {
		if err := j.policy.PathAllowed(c.Path); err != nil {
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
	fmt.Fprintf(j.Log, "candidate %s\n", candTree)

	// 6. Independent checks on the frozen candidate.
	cand, err := verifyTree(ctx, j.Common, work, candDir, candTree, evidence.PhaseCandidate, j.policy)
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
	if worker != nil {
		files[worker.Log] = workerLog
	}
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
		RunID:           runID,
		CreatedAt:       time.Now().UTC().Format(time.RFC3339),
		Tool:            evidence.Tool{Name: "nonnofactory", Version: j.Version},
		EvidenceClass:   class,
		Task:            j.task,
		Source:          j.source,
		Adapter:         info,
		Worker:          worker,
		Policy:          j.policy,
		Candidate:       evidence.Candidate{Tree: candTree, GitCommit: j.candidateCommit, Changes: changes},
		Checks:          append(base.results, cand.results...),
		RegressionProof: red,
		Environment: evidence.Environment{
			OS: runtime.GOOS, Arch: runtime.GOARCH, Runtime: runtime.Version(), Isolation: j.Isolation,
		},
		Verdict: verdict,
	}
	bundle := filepath.Join(j.OutDir, m.RunID)
	if err := evidence.Write(bundle, m, files, j.Key); err != nil {
		return nil, err
	}
	fmt.Fprintf(j.Log, "verdict   %s (%s evidence, %s isolation)\n", verdict, class, j.Isolation)
	return &Result{
		RunID: m.RunID, BundleDir: bundle, Manifest: m,
		KeyID: evidence.KeyID(j.Key.Public().(ed25519.PublicKey)),
	}, nil
}

// ReplayOptions configures a replay.
type ReplayOptions struct {
	Common            // only Log, Isolation and CacheDir are used
	Repo       string // required for git sources
	PolicyFile string // for git sources: as given to Attest
}

// Replay rebuilds the candidate of an already verified bundle from a trusted
// source and re-runs the checks. For a fixture the trusted source is the
// built-in fixture; for a git source it is the verifier's own clone.
// Commands always come from locally resolved policy, never from the bundle.
func Replay(ctx context.Context, bundleDir string, m *evidence.Manifest, o ReplayOptions) error {
	if err := o.defaults(); err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "nonnofactory-replay-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	baseDir, dir := filepath.Join(work, "base"), filepath.Join(work, "rebuilt")

	var pol policy.Policy
	switch m.Source.Kind {
	case "fixture":
		fx, err := fixture.Get(m.Source.ID)
		if err != nil {
			return err
		}
		pol = fx.Policy
		if fx.BaseTree != m.Source.BaseTree {
			return errors.New("bundle base differs from the pinned local fixture")
		}
		if err := fx.Materialize(baseDir); err != nil {
			return err
		}
		if err := overlay(baseDir, dir, bundleDir, m, pol); err != nil {
			return err
		}
	case "git":
		if o.Repo == "" {
			return errors.New("replaying a git source needs --repo pointing at a clone that has both commits")
		}
		if pol, err = resolvePolicy(ctx, o.Repo, m.Source.GitCommit, o.PolicyFile); err != nil {
			return err
		}
		if err := gitsrc.Export(ctx, o.Repo, m.Source.GitCommit, baseDir); err != nil {
			return err
		}
		if m.Candidate.GitCommit != "" {
			err = gitsrc.Export(ctx, o.Repo, m.Candidate.GitCommit, dir)
		} else {
			// The candidate was never a commit: rebuild it from the trusted
			// base commit plus the post-images.
			err = overlay(baseDir, dir, bundleDir, m, pol)
		}
		if err != nil {
			return err
		}
	default:
		return fmt.Errorf("cannot replay source kind %q", m.Source.Kind)
	}
	if pol.Digest != m.Policy.Digest {
		return errors.New("bundle policy differs from the trusted local policy")
	}

	baseFiles, err := workspace.Files(baseDir)
	if err != nil {
		return err
	}
	if got := workspace.DigestOf(baseFiles); got != m.Source.BaseTree {
		return fmt.Errorf("local base is %s, bundle claims %s", got, m.Source.BaseTree)
	}
	candFiles, err := workspace.Files(dir)
	if err != nil {
		return err
	}
	tree := workspace.DigestOf(candFiles)
	if tree != m.Candidate.Tree {
		return fmt.Errorf("rebuilt candidate is %s, bundle claims %s", tree, m.Candidate.Tree)
	}
	if !reflect.DeepEqual(diffTrees(baseFiles, candFiles), m.Candidate.Changes) {
		return errors.New("the change list in the bundle differs from the real difference")
	}
	got, err := verifyTree(ctx, o.Common, work, dir, tree, evidence.PhaseCandidate, pol)
	if err != nil {
		return err
	}
	if passed := allPassed(got.results); passed != (m.Verdict == evidence.VerdictVerified) {
		return fmt.Errorf("replay disagrees with the bundle: checks passed=%v, verdict=%s", passed, m.Verdict)
	}
	return nil
}

// overlay rebuilds a candidate in dir from a trusted base and the
// post-images of a bundle, refusing any path outside the policy scope.
func overlay(baseDir, dir, bundleDir string, m *evidence.Manifest, pol policy.Policy) error {
	if err := workspace.Copy(baseDir, dir); err != nil {
		return err
	}
	for _, c := range m.Candidate.Changes {
		if err := pol.PathAllowed(c.Path); err != nil {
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
	return nil
}
