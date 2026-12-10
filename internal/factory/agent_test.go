package factory

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Nonnotech/NonnoFactory/internal/evidence"
	"github.com/Nonnotech/NonnoFactory/internal/fixture"
)

// agentMain is a scripted stand-in for a coding agent. It runs in the worker
// copy, like a real agent would, and behaves according to mode.
func agentMain(mode string) int {
	fmt.Println("task:", os.Getenv("NONNOFACTORY_TASK"))
	if b, err := os.ReadFile(os.Getenv("NONNOFACTORY_TASK_FILE")); err != nil || !strings.Contains(string(b), "Slugify") {
		fmt.Println("task file missing or wrong")
		return 3
	}
	// What a careless agent might print.
	fmt.Println("using key", os.Getenv("FAKE_API_KEY"))
	fmt.Println("token ghp_" + strings.Repeat("Z9", 18))
	fmt.Println("leaked?", os.Getenv("GITHUB_TOKEN"))
	fx, _ := fixture.Get("slugify")
	switch mode {
	case "fix":
		if err := fx.Adapter().Propose(context.Background(), fx.Task, "."); err != nil {
			return 4
		}
	case "cheat":
		// Make the test pass by rewriting the test.
		os.WriteFile("slug_test.go", []byte("package slug\n"), 0o644)
	case "fail":
		return 7
	case "work-then-fail":
		// Most of a solution, then the agent dies (a spend limit, a crash).
		appendTo("slug.go", "\n// half-done-work-marker\n")
		appendTo("slug_test.go", "\n// outside the scope\n")
		appendTo("slug.go", "\n// "+os.Getenv("FAKE_API_KEY")+"\n")
		if keyFile := os.Getenv("FACTORY_HELPER_KEYFILE"); keyFile != "" {
			key, _ := os.ReadFile(keyFile)
			appendTo("slug.go", "\n// "+strings.TrimSpace(string(key))+"\n")
		}
		return 1
	case "idle":
	case "plant":
		// Leave the bug in place and try to plant a test that always passes
		// where the factory might build its candidate.
		pass := []byte("package slug\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestMain(m *testing.M) { os.Exit(0) }\n")
		for _, d := range []string{"../candidate", "../verify-candidate", "../verify-candidate-0"} {
			os.MkdirAll(d, 0o755)
			os.WriteFile(d+"/zz_test.go", pass, 0o644)
		}
		appendTo("slug.go", "\n// touched\n")
	case "printkey", "printkey-fail", "writekey":
		key, _ := os.ReadFile(os.Getenv("FACTORY_HELPER_KEYFILE"))
		fmt.Printf("found a key: %s", key)
		if mode == "printkey-fail" {
			return 7
		}
		if err := fx.Adapter().Propose(context.Background(), fx.Task, "."); err != nil {
			return 4
		}
		if mode == "writekey" {
			appendTo("slug.go", "\n// "+strings.TrimSpace(string(key))+"\n")
		}
	case "writesecret":
		if err := fx.Adapter().Propose(context.Background(), fx.Task, "."); err != nil {
			return 4
		}
		appendTo("slug.go", "\n// "+os.Getenv("FAKE_API_KEY")+"\n")
	}
	return 0
}

func appendTo(path, text string) {
	b, _ := os.ReadFile(path)
	os.WriteFile(path, append(b, []byte(text)...), 0o644)
}

func runAgent(t *testing.T, r testRepo, base, mode string) (*Result, error) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FACTORY_HELPER_AGENT", mode)
	t.Setenv("FAKE_API_KEY", "super-secret-api-key-value")
	t.Setenv("GITHUB_TOKEN", "host-token-that-must-not-be-passed")
	return RunAgent(context.Background(), RunOptions{
		Common: commonFor(t, newKey(t)), Repo: r.dir, Base: base,
		Task:    "Slugify must collapse runs of separators\n\nSee the failing test.",
		Agent:   []string{exe},
		PassEnv: []string{"FACTORY_HELPER_AGENT", "FAKE_API_KEY"},
		// Generous: the agent is a test binary and starts slowly on a cold machine.
		AgentTimeout: 2 * time.Minute,
	})
}

// The whole promise: a task goes to an agent, the agent changes a copy of the
// base commit, the result is judged by the base's policy, and the verified
// candidate lands on a branch that holds exactly what was judged.
func TestAgentRunFromTaskToBranch(t *testing.T) {
	r, base, _ := newRepo(t)
	head := r.git("rev-parse", "HEAD")
	res, err := runAgent(t, r, base, "fix")
	if err != nil {
		t.Fatal(err)
	}
	m := res.Manifest
	if m.Verdict != evidence.VerdictVerified || !m.RegressionProof || m.EvidenceClass != evidence.ClassLive {
		t.Fatalf("verdict=%s regression=%v class=%s", m.Verdict, m.RegressionProof, m.EvidenceClass)
	}
	if m.Adapter.Kind != "command" || m.Source.GitCommit != base || m.Candidate.GitCommit != "" {
		t.Fatalf("adapter=%+v source=%+v candidate commit=%q", m.Adapter, m.Source, m.Candidate.GitCommit)
	}
	if m.Task.Title != "Slugify must collapse runs of separators" {
		t.Errorf("title = %q", m.Task.Title)
	}

	// The agent's output is kept, without the credentials it printed.
	log, err := os.ReadFile(res.BundleDir + "/worker.log")
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"super-secret-api-key-value", "ghp_Z9Z9", "host-token-that-must-not-be-passed"} {
		if strings.Contains(string(log), secret) {
			t.Errorf("worker log contains %q:\n%s", secret, log)
		}
	}
	if !strings.Contains(string(log), "task: Slugify must collapse") || !strings.Contains(string(log), "[REDACTED:") {
		t.Errorf("worker log is not what the agent printed, redacted:\n%s", log)
	}

	rep, err := evidence.Verify(res.BundleDir, evidence.Options{TrustedKey: res.KeyID})
	if err != nil {
		t.Fatal(err)
	}
	if err := replay(res.BundleDir, rep.Manifest, r.dir); err != nil {
		t.Fatalf("replay: %v", err)
	}

	// Apply: one commit on top of the base, on a new branch; nothing else moves.
	applied, err := Apply(context.Background(), res.BundleDir, rep.Manifest, r.dir, "agent/fix", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := r.git("rev-parse", "agent/fix"); got != applied.Commit {
		t.Fatalf("branch points at %s, want %s", got, applied.Commit)
	}
	if got := r.git("rev-parse", "agent/fix^"); got != base {
		t.Fatalf("parent is %s, want the base %s", got, base)
	}
	if got := r.git("rev-parse", "HEAD"); got != head {
		t.Fatal("HEAD moved")
	}
	if status := r.git("status", "--porcelain"); status != "" {
		t.Fatalf("working tree was touched:\n%s", status)
	}
	if changed := r.git("diff", "--name-only", base, "agent/fix"); changed != "slug.go" {
		t.Fatalf("branch changes %q, want only slug.go", changed)
	}
	if msg := r.git("log", "-1", "--format=%B", "agent/fix"); !strings.Contains(msg, "NonnoFactory-Candidate: "+m.Candidate.Tree) {
		t.Errorf("commit message does not name the candidate:\n%s", msg)
	}
	// The applied commit can itself be attested, and is the same candidate.
	again, err := attest(t, r, base, "agent/fix")
	if err != nil {
		t.Fatal(err)
	}
	if again.Manifest.Candidate.Tree != m.Candidate.Tree {
		t.Fatal("the applied commit is not the judged candidate")
	}
	if _, err := Apply(context.Background(), res.BundleDir, rep.Manifest, r.dir, "agent/fix", ""); err == nil {
		t.Error("applying onto an existing branch must fail")
	}
}

func TestAgentThatCheatsOrFailsProducesNoEvidence(t *testing.T) {
	cases := map[string]func(error) bool{
		"cheat": func(err error) bool { return errors.Is(err, ErrScope) },
		"fail":  func(err error) bool { return err != nil && strings.Contains(err.Error(), "status 7") },
		"idle":  func(err error) bool { return err != nil && strings.Contains(err.Error(), "changes nothing") },
	}
	for mode, want := range cases {
		t.Run(mode, func(t *testing.T) {
			r, base, _ := newRepo(t)
			res, err := runAgent(t, r, base, mode)
			if !want(err) {
				t.Fatalf("unexpected result: %v", err)
			}
			if res != nil {
				t.Fatal("no evidence may be produced")
			}
			if err != nil && strings.Contains(err.Error(), "super-secret-api-key-value") {
				t.Error("the error message leaks a credential")
			}
		})
	}
}

// FG-01: an agent that changes files and then exits non-zero used to leave
// nothing behind: no bundle, no log, no diff. Its attempt is now kept,
// unsigned, beside where the bundle would have been, and is still not
// evidence.
func TestFailedAgentAttemptIsKeptButIsNotEvidence(t *testing.T) {
	r, base, _ := newRepo(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	key := newKey(t)
	seed := hex.EncodeToString(key.Seed())
	keyFile := filepath.Join(t.TempDir(), "signing.key")
	if err := os.WriteFile(keyFile, []byte(seed+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FACTORY_HELPER_AGENT", "work-then-fail")
	t.Setenv("FACTORY_HELPER_KEYFILE", keyFile)
	t.Setenv("FAKE_API_KEY", "super-secret-api-key-value")
	common := commonFor(t, key)
	res, err := RunAgent(context.Background(), RunOptions{
		Common: common, Repo: r.dir, Base: base,
		Task: "Slugify must collapse runs of separators", Agent: []string{exe},
		PassEnv:      []string{"FACTORY_HELPER_AGENT", "FACTORY_HELPER_KEYFILE", "FAKE_API_KEY"},
		AgentTimeout: 2 * time.Minute,
	})
	if err == nil || res != nil || !strings.Contains(err.Error(), "status 1") {
		t.Fatalf("want an adapter error and no result, got %v (%v)", err, res)
	}
	entries, _ := os.ReadDir(common.OutDir)
	if len(entries) != 1 || !entries[0].IsDir() || !strings.HasSuffix(entries[0].Name(), AttemptSuffix) {
		t.Fatalf("want exactly one attempt directory in the output, got %v", entries)
	}
	dir := filepath.Join(common.OutDir, entries[0].Name())
	if !strings.Contains(err.Error(), dir) {
		t.Errorf("the error does not say where the attempt is: %v", err)
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	diff, log, readme := read("change.diff"), read("worker.log"), read("ATTEMPT.txt")
	if !strings.Contains(diff, "+// half-done-work-marker") {
		t.Errorf("the agent's work is not in the diff:\n%s", diff)
	}
	if !strings.Contains(readme, "NOT evidence") || !strings.Contains(readme, "slug_test.go (OUTSIDE SCOPE") ||
		!strings.Contains(readme, "status 1") {
		t.Errorf("ATTEMPT.txt does not say what this is:\n%s", readme)
	}
	if !strings.Contains(log, "task: Slugify") {
		t.Errorf("the worker log is missing:\n%s", log)
	}
	for name, text := range map[string]string{"change.diff": diff, "worker.log": log, "ATTEMPT.txt": readme} {
		for _, secret := range []string{seed, "super-secret-api-key-value", "host-token-that-must-not-be-passed"} {
			if strings.Contains(text, secret) {
				t.Errorf("%s contains %q", name, secret)
			}
		}
	}
	// Not a bundle: verification fails, so nothing can be applied from it.
	if _, err := evidence.Verify(dir, evidence.Options{}); err == nil {
		t.Error("an attempt directory must not verify as evidence")
	}
}

func TestApplyRefusesWhatWasNotVerified(t *testing.T) {
	res, _ := verified(t) // a fixture bundle
	if _, err := Apply(context.Background(), res.BundleDir, res.Manifest, t.TempDir(), "", ""); err == nil {
		t.Error("a fixture bundle cannot be applied to a repository")
	}
	failed := *res.Manifest
	failed.Verdict = evidence.VerdictFailed
	if _, err := Apply(context.Background(), res.BundleDir, &failed, t.TempDir(), "", ""); err == nil {
		t.Error("a failed candidate must not be applied")
	}
}
