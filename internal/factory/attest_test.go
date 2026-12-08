package factory

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Nonnotech/NonnoFactory/internal/evidence"
)

const repoPolicy = `{
  "allowed_paths": ["**"],
  "protected_paths": ["slug_test.go"],
  "checks": [{"id": "unit", "argv": ["go", "test", "-count=1", "./..."], "timeout_seconds": 120}]
}
`

type testRepo struct {
	t   *testing.T
	dir string
}

func (r testRepo) git(args ...string) string {
	r.t.Helper()
	full := append([]string{"-C", r.dir, "-c", "user.name=Test", "-c", "user.email=test@example.com",
		"-c", "commit.gpgsign=false", "-c", "core.autocrlf=false"}, args...)
	out, err := exec.Command("git", full...).CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r testRepo) write(rel, content string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, rel), []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r testRepo) commit(msg string) string {
	r.git("add", "-A")
	r.git("commit", "-q", "-m", msg)
	return r.git("rev-parse", "HEAD")
}

// newRepo builds a real repository: the buggy fixture with a policy file as
// the first commit, the recorded fix as the second.
func newRepo(t *testing.T) (r testRepo, base, fix string) {
	t.Helper()
	needGo(t)
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	fx := slugify(t)
	r = testRepo{t, t.TempDir()}
	r.git("init", "-q", "-b", "main")
	// Identity for commits made by the code under test (apply), which runs
	// git without the -c flags used by this helper.
	r.git("config", "user.name", "Test")
	r.git("config", "user.email", "test@example.com")
	r.git("config", "commit.gpgsign", "false")
	if err := fx.Materialize(r.dir); err != nil {
		t.Fatal(err)
	}
	r.write("nonnofactory.json", repoPolicy)
	base = r.commit("initial")
	if err := fx.Adapter().Propose(context.Background(), fx.Task, r.dir); err != nil {
		t.Fatal(err)
	}
	fix = r.commit("fix: collapse separators in Slugify")
	return r, base, fix
}

func attest(t *testing.T, r testRepo, base, cand string) (*Result, error) {
	t.Helper()
	return Attest(context.Background(), AttestOptions{
		Common: commonFor(t, newKey(t)), Repo: r.dir, Base: base, Candidate: cand,
	})
}

// A real commit in a real repository: red on the base commit, green on the
// candidate commit, evidence bound to both commit ids, replayable from a clone.
func TestAttestCommit(t *testing.T) {
	r, base, fix := newRepo(t)
	res, err := attest(t, r, "HEAD~1", "main") // revisions, not ids: they must be resolved
	if err != nil {
		t.Fatal(err)
	}
	m := res.Manifest
	if m.Verdict != evidence.VerdictVerified || !m.RegressionProof || m.EvidenceClass != evidence.ClassLive {
		t.Fatalf("verdict=%s regression=%v class=%s", m.Verdict, m.RegressionProof, m.EvidenceClass)
	}
	if m.Source.Kind != "git" || m.Source.GitCommit != base || m.Candidate.GitCommit != fix {
		t.Fatalf("evidence must name the exact commits: %+v %+v", m.Source, m.Candidate)
	}
	if m.Task.Title != "fix: collapse separators in Slugify" {
		t.Errorf("title = %q", m.Task.Title)
	}
	if len(m.Candidate.Changes) != 1 || m.Candidate.Changes[0].Path != "slug.go" {
		t.Errorf("changes = %+v", m.Candidate.Changes)
	}
	rep, err := evidence.Verify(res.BundleDir, evidence.Options{TrustedKey: res.KeyID})
	if err != nil {
		t.Fatal(err)
	}
	if err := replay(res.BundleDir, rep.Manifest, r.dir); err != nil {
		t.Fatalf("replay from the repository: %v", err)
	}
	if err := replay(res.BundleDir, rep.Manifest, ""); err == nil {
		t.Error("replay of a git source without a repository must fail")
	}

	// A clone made later, with other commits on top, still replays.
	clone := filepath.Join(t.TempDir(), "clone")
	if out, err := exec.Command("git", "clone", "-q", r.dir, clone).CombinedOutput(); err != nil {
		t.Fatalf("clone: %v\n%s", err, out)
	}
	if err := replay(res.BundleDir, rep.Manifest, clone); err != nil {
		t.Fatalf("replay from a fresh clone: %v", err)
	}
}

// The candidate cannot weaken what judges it.
func TestAttestRejectsCandidatesThatTouchTheirJudges(t *testing.T) {
	cases := map[string]func(r testRepo){
		"edits a protected test": func(r testRepo) {
			r.write("slug_test.go", "package slug\n")
		},
		"edits the policy file": func(r testRepo) {
			r.write("nonnofactory.json", strings.Replace(repoPolicy, `"go", "test", "-count=1", "./..."`, `"true"`, 1))
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			r, _, fix := newRepo(t)
			change(r)
			evil := r.commit("sneaky")
			if _, err := attest(t, r, fix, evil); !errors.Is(err, ErrScope) {
				t.Fatalf("want ErrScope, got %v", err)
			}
		})
	}
}

// Policy is read from the base commit. A candidate that rewrites the policy
// to a trivial check is still judged by the base's checks.
func TestPolicyComesFromTheBaseNeverTheCandidate(t *testing.T) {
	r, base, _ := newRepo(t)
	res, err := attest(t, r, base, "main")
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Manifest.Policy.Checks[0].Argv[0]; got != "go" {
		t.Fatalf("policy command = %q", got)
	}
	protected := false
	for _, p := range res.Manifest.Policy.ProtectedPaths {
		protected = protected || p == "nonnofactory.json"
	}
	if !protected {
		t.Error("a policy file in the repository must be protected automatically")
	}
}

// When the checks already pass on the base, the evidence says so: it shows
// no regression, and does not claim a fix.
func TestAttestWithoutRegressionProof(t *testing.T) {
	r, _, fix := newRepo(t)
	r.write("README.md", "# slug\n")
	docs := r.commit("docs: add readme")
	res, err := attest(t, r, fix, docs)
	if err != nil {
		t.Fatal(err)
	}
	if res.Manifest.Verdict != evidence.VerdictVerified || res.Manifest.RegressionProof {
		t.Fatalf("verdict=%s regression=%v", res.Manifest.Verdict, res.Manifest.RegressionProof)
	}
	if _, err := evidence.Verify(res.BundleDir, evidence.Options{}); err != nil {
		t.Fatal(err)
	}
}

func TestAttestInputErrors(t *testing.T) {
	r, base, _ := newRepo(t)
	if _, err := attest(t, r, base, base); err == nil {
		t.Error("identical commits must be refused")
	}
	if _, err := attest(t, r, base, "--upload-pack=x"); err == nil {
		t.Error("a revision that looks like an option must be refused")
	}
	if _, err := attest(t, r, base, "no-such-branch"); err == nil {
		t.Error("an unknown revision must be refused")
	}
	r.git("rm", "-q", "nonnofactory.json")
	noPolicy := r.commit("remove policy")
	r.write("x.txt", "x")
	next := r.commit("change")
	if _, err := attest(t, r, noPolicy, next); err == nil || !strings.Contains(err.Error(), "nonnofactory.json") {
		t.Errorf("a base without policy must be refused with a hint, got %v", err)
	}
}
