package factory

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Nonnotech/NonnoFactory/internal/evidence"
	"github.com/Nonnotech/NonnoFactory/internal/gitsrc"
)

const (
	goldenBundle = "../../examples/live-run/testdata/evidence"
	goldenKey    = "sha256:d1a0e5cd2ebc33fc04f51d3adffecb341a8c684c54d4171a1a098d7a3fc13cea"
)

// demoRepo rebuilds the deterministic demo repository.
func demoRepo(t *testing.T) (dir, commit string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	fx := slugify(t)
	dir = t.TempDir()
	if err := fx.MaterializeRepo(dir); err != nil {
		t.Fatal(err)
	}
	commit, err := gitsrc.InitDeterministic(context.Background(), dir, "slugify demo: failing test and task")
	if err != nil {
		t.Fatal(err)
	}
	return dir, commit
}

// The demo repository must have the same commit id for everyone, on every
// platform and with any Git configuration; otherwise recorded evidence could
// not be replayed.
func TestDemoRepositoryIsDeterministic(t *testing.T) {
	_, commit := demoRepo(t)
	if want := slugify(t).RepoCommit; commit != want {
		t.Fatalf("demo repository commit is %s, pinned as %s", commit, want)
	}
}

// The recorded live-model run stays verifiable: this guards the bundle
// format against accidental incompatible changes, and re-runs the checks on
// what the model wrote, from a base rebuilt from nothing.
func TestRecordedLiveRunVerifiesAndReplays(t *testing.T) {
	rep, err := evidence.Verify(goldenBundle, evidence.Options{TrustedKey: goldenKey})
	if err != nil {
		t.Fatalf("the recorded bundle no longer verifies: %v", err)
	}
	m := rep.Manifest
	if m.Verdict != evidence.VerdictVerified || !m.RegressionProof || m.EvidenceClass != evidence.ClassLive {
		t.Fatalf("verdict=%s regression=%v class=%s", m.Verdict, m.RegressionProof, m.EvidenceClass)
	}
	if m.Adapter.Kind != "command" || m.Worker == nil || m.Worker.DurationMS <= 0 {
		t.Fatalf("the bundle must record a worker command and its duration: %+v %+v", m.Adapter, m.Worker)
	}
	if m.Source.GitCommit != slugify(t).RepoCommit {
		t.Fatalf("the bundle is about base %s, the demo repository is %s", m.Source.GitCommit, slugify(t).RepoCommit)
	}
	log, err := os.ReadFile(filepath.Join(goldenBundle, m.Worker.Log))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "total_cost_usd") {
		t.Error("the worker log should carry the agent's cost report")
	}

	needGo(t)
	repo, _ := demoRepo(t)
	if err := replay(goldenBundle, m, repo); err != nil {
		t.Fatalf("replay of the recorded run: %v", err)
	}
	// And it can still be applied: one commit on the pinned base.
	exec.Command("git", "-C", repo, "config", "user.name", "Test").Run()
	exec.Command("git", "-C", repo, "config", "user.email", "test@example.com").Run()
	applied, err := Apply(context.Background(), goldenBundle, m, repo, "recorded", "")
	if err != nil {
		t.Fatal(err)
	}
	if applied.Commit == "" {
		t.Fatal("no commit")
	}
}
