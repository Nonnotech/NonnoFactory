package factory

// Regression tests for the findings of the independent audit recorded in
// docs/audit/2026-12-08-independent-audit.md. Each test names its finding.

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Nonnotech/NonnoFactory/internal/evidence"
	"github.com/Nonnotech/NonnoFactory/internal/policy"
	"github.com/Nonnotech/NonnoFactory/internal/workspace"
)

// A-01: attributes in the commit under review must not change what is
// snapshotted. With `git archive`, export-ignore hid files from the scope
// gate and from the checks.
func TestAttributesInTheCandidateCannotHideFiles(t *testing.T) {
	r, _, _ := newRepo(t)
	r.write("nonnofactory.json", `{
  "allowed_paths": ["**"],
  "protected_paths": ["slug_test.go", "ci/"],
  "checks": [{"id": "unit", "argv": ["go", "test", "-count=1", "./..."], "timeout_seconds": 120}]
}
`)
	base := r.commit("policy: protect ci/")

	// In scope, but hidden: it must still appear in the change list.
	r.write("extra.go", "package slug\n\n// Extra is new.\nconst Extra = 1\n")
	r.write(".gitattributes", "extra.go export-ignore\n")
	hidden := r.commit("add a file and hide it from archives")
	res, err := attest(t, r, base, hidden)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, c := range res.Manifest.Candidate.Changes {
		paths = append(paths, c.Path)
	}
	if got := strings.Join(paths, " "); got != ".gitattributes extra.go" {
		t.Fatalf("changes = %q, want every file the commit added", got)
	}

	// Out of scope and hidden: it must be rejected.
	if err := os.MkdirAll(filepath.Join(r.dir, "ci"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.write("ci/deploy.yml", "on: push\n")
	r.write(".gitattributes", "extra.go export-ignore\nci/deploy.yml export-ignore\n")
	evil := r.commit("touch a protected path and hide it")
	if _, err := attest(t, r, hidden, evil); !errors.Is(err, ErrScope) {
		t.Fatalf("a hidden change to a protected path must be a scope rejection, got %v", err)
	}
}

// A-01: content must be the stored blob, whatever the commit's attributes say.
func TestExportedContentIsTheStoredBlob(t *testing.T) {
	r, base, _ := newRepo(t)
	r.write("stamp.txt", "id: $Format:%H$\nline\n")
	r.write(".gitattributes", "stamp.txt export-subst\n")
	cand := r.commit("add a file that archives would rewrite")
	res, err := attest(t, r, base, cand)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(res.BundleDir, "files", "stamp.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "id: $Format:%H$\nline\n" {
		t.Fatalf("post-image was rewritten on export: %q", b)
	}
}

// A-06: a submodule entry is refused, not exported as an empty directory.
func TestSubmoduleEntryIsRefused(t *testing.T) {
	r, base, _ := newRepo(t)
	r.git("update-index", "--add", "--cacheinfo", "160000,1111111111111111111111111111111111111111,vendor/lib")
	// Commit the index as it is: `add -A` would drop the entry again.
	r.git("commit", "-q", "-m", "add a submodule entry")
	cand := r.git("rev-parse", "HEAD")
	_, err := attest(t, r, base, cand)
	if err == nil || !strings.Contains(err.Error(), "submodules") {
		t.Fatalf("want an error about submodules, got %v", err)
	}
}

// A-02: a worker that writes next to its own directory must not reach the
// candidate. The planted test would make an unfixed candidate pass.
func TestWorkerCannotPlantFilesInTheCandidate(t *testing.T) {
	r, base, _ := newRepo(t)
	res, err := runAgent(t, r, base, "plant")
	if err != nil {
		t.Fatal(err)
	}
	m := res.Manifest
	if m.Verdict != evidence.VerdictFailed {
		t.Fatalf("verdict = %s: the candidate does not fix the bug and must fail", m.Verdict)
	}
	if len(m.Candidate.Changes) != 1 || m.Candidate.Changes[0].Path != "slug.go" {
		t.Fatalf("changes = %+v", m.Candidate.Changes)
	}
	if m.RegressionProof {
		t.Error("A-11: a failed candidate cannot carry a regression proof")
	}
}

// A-02: copying never merges into something that is already there.
func TestCopyRefusesAnExistingDestination(t *testing.T) {
	src, parent := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(parent, "dst")
	if err := os.Mkdir(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := workspace.Copy(src, dst); err == nil {
		t.Fatal("copy into an existing directory must fail")
	}
}

// A-03: the signing key is readable by a worker in process isolation. It
// must at least never be stored: not in a log, not in an error.
func TestSigningKeyNeverReachesAnArtifact(t *testing.T) {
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
	run := func(mode string) (*Result, error) {
		t.Setenv("FACTORY_HELPER_AGENT", mode)
		t.Setenv("FACTORY_HELPER_KEYFILE", keyFile)
		return RunAgent(context.Background(), RunOptions{
			Common: commonFor(t, key), Repo: r.dir, Base: base,
			Task: "Slugify must collapse runs of separators", Agent: []string{exe},
			PassEnv: []string{"FACTORY_HELPER_AGENT", "FACTORY_HELPER_KEYFILE"}, AgentTimeout: 2 * time.Minute,
		})
	}

	res, err := run("printkey")
	if err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(res.BundleDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("empty bundle")
	}
	filepath.WalkDir(res.BundleDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), seed) {
				t.Errorf("%s contains the signing key", p)
			}
		}
		return nil
	})

	// The agent fails after printing the key: the error text shows the log tail.
	if _, err := run("printkey-fail"); err == nil || strings.Contains(err.Error(), seed) {
		t.Fatalf("the error must not carry the key: %v", err)
	}

	// The agent writes the key into a file it may change: no bundle at all.
	res, err = run("writekey")
	if err == nil || !strings.Contains(err.Error(), "contains the signing key") {
		t.Fatalf("want a refusal to write evidence, got %v (bundle %v)", err, res)
	}
}

// A-15: a credential handed to the worker must not travel in a post-image.
func TestPassedSecretInAChangedFileStopsTheBundle(t *testing.T) {
	r, base, _ := newRepo(t)
	_, err := runAgent(t, r, base, "writesecret")
	if err == nil || !strings.Contains(err.Error(), "--pass-env") {
		t.Fatalf("want a refusal to write evidence, got %v", err)
	}
}

// A-05: every check runs on its own copy of the tree, so what one check
// writes is not there for the next, and results belong to the named tree.
func TestChecksDoNotShareATree(t *testing.T) {
	needGo(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "src")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "marker.txt"), []byte("original\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tree, err := workspace.Digest(src)
	if err != nil {
		t.Fatal(err)
	}
	pol := policy.Policy{
		AllowedPaths: []string{"**"},
		Checks: []policy.Check{
			{ID: "mutate", Argv: []string{exe, "-test.run", "^TestHelperCheck$", "mutate"}, TimeoutSeconds: 60},
			{ID: "expect", Argv: []string{exe, "-test.run", "^TestHelperCheck$", "expect"}, TimeoutSeconds: 60},
		},
		Env: map[string]string{"FACTORY_HELPER_CHECK": "1"},
	}.Sealed()
	c := Common{Log: io.Discard, Isolation: evidence.IsolationProcess}
	got, err := verifyTree(context.Background(), c, t.TempDir(), src, tree, evidence.PhaseCandidate, pol)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.results) != 2 || !got.results[0].Passed() {
		t.Fatalf("results = %+v", got.results)
	}
	if !got.results[1].Passed() {
		t.Fatalf("the second check saw what the first one wrote:\n%s", got.logs["checks/candidate-expect.log"])
	}
}

// A-05: a check that rewrites the snapshot the evidence is built from makes
// the run fail; its results are not attributed to that snapshot.
func TestCheckThatRewritesTheSnapshotFailsTheRun(t *testing.T) {
	needGo(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "src")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "marker.txt"), []byte("original\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tree, _ := workspace.Digest(src)
	pol := policy.Policy{
		AllowedPaths: []string{"**"},
		Checks:       []policy.Check{{ID: "escape", Argv: []string{exe, "-test.run", "^TestHelperCheck$", "escape"}, TimeoutSeconds: 60}},
		Env:          map[string]string{"FACTORY_HELPER_CHECK": "1", "FACTORY_HELPER_TARGET": filepath.Join(src, "marker.txt")},
	}.Sealed()
	c := Common{Log: io.Discard, Isolation: evidence.IsolationProcess}
	_, err = verifyTree(context.Background(), c, t.TempDir(), src, tree, evidence.PhaseCandidate, pol)
	if err == nil || !strings.Contains(err.Error(), "changed while its checks ran") {
		t.Fatalf("want the run to fail, got %v", err)
	}
}

// TestHelperCheck is a policy check used by the two tests above.
func TestHelperCheck(t *testing.T) {
	if os.Getenv("FACTORY_HELPER_CHECK") == "" {
		t.Skip("helper for the check isolation tests")
	}
	mode := os.Args[len(os.Args)-1]
	switch mode {
	case "mutate":
		if err := os.WriteFile("marker.txt", []byte("changed\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	case "expect":
		if b, _ := os.ReadFile("marker.txt"); string(b) != "original\n" {
			t.Fatalf("marker.txt is %q", b)
		}
	case "escape":
		if err := os.WriteFile(os.Getenv("FACTORY_HELPER_TARGET"), []byte("changed\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// A-04: replay executes the commands of the policy at the base commit. When
// the signer is not pinned, only the bundle chose that commit, so replay
// must not start until the operator names the base.
func TestReplayOfAnUnpinnedRepositoryBundleNeedsTheBase(t *testing.T) {
	r, base, fix := newRepo(t)
	res, err := attest(t, r, base, fix)
	if err != nil {
		t.Fatal(err)
	}
	unpinned := func(baseRev string) error {
		return Replay(context.Background(), res.BundleDir, res.Manifest, ReplayOptions{
			Common: Common{CacheDir: cacheDir()}, Repo: r.dir, Base: baseRev,
		})
	}
	if err := unpinned(""); !errors.Is(err, ErrUntrustedReplay) {
		t.Fatalf("replay without a pinned signer or a named base must be refused, got %v", err)
	}
	if err := unpinned(fix); !errors.Is(err, ErrUntrustedReplay) {
		t.Fatalf("replay with another base must be refused, got %v", err)
	}
	if err := unpinned(base); err != nil {
		t.Fatalf("replay with the base named by the operator: %v", err)
	}
}

// B-01: a fixture bundle carries its candidate. Without a pinned signer,
// only the recorded fix may be replayed; anything else is code from the
// bundle, which must not run. The marker shows whether it ran.
func TestReplayOfAnUnpinnedFixtureBundleRunsNoForeignCode(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	res, _, err := runDemo(t, funcAdapter(func(dir string) error {
		fx := slugify(t)
		if err := fx.Adapter().Propose(context.Background(), fx.Task, dir); err != nil {
			return err
		}
		p := filepath.Join(dir, "slug.go")
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		extra := "\nfunc init() { os.WriteFile(" + `"` + filepath.ToSlash(marker) + `"` + ", []byte(\"x\"), 0o644) }\n"
		src := strings.Replace(string(b), `import "strings"`, "import (\n\t\"os\"\n\t\"strings\"\n)", 1) + extra
		return os.WriteFile(p, []byte(src), 0o644)
	}))
	if err != nil {
		t.Fatal(err)
	}
	if res.Manifest.Verdict != evidence.VerdictVerified {
		t.Fatalf("setup: verdict = %s", res.Manifest.Verdict)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("setup: the candidate's code did not run during the original checks: %v", err)
	}
	os.Remove(marker)

	err = Replay(context.Background(), res.BundleDir, res.Manifest, ReplayOptions{Common: Common{CacheDir: cacheDir()}})
	if !errors.Is(err, ErrUntrustedReplay) {
		t.Fatalf("want a refusal, got %v", err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("code from an unpinned bundle was executed")
	}

	// The recorded fix needs no pinned signer: its code is the fixture's own.
	good, _ := verified(t)
	if err := Replay(context.Background(), good.BundleDir, good.Manifest, ReplayOptions{Common: Common{CacheDir: cacheDir()}}); err != nil {
		t.Fatalf("replay of the recorded fix: %v", err)
	}
}

// A-10: replay runs the base checks too, so a signer cannot claim a fix on
// a base whose checks pass.
func TestReplayChecksTheRegressionClaim(t *testing.T) {
	r, _, fix := newRepo(t)
	r.write("README.md", "# slug\n")
	docs := r.commit("docs: add readme")
	key := newKey(t)
	res, err := Attest(context.Background(), AttestOptions{Common: commonFor(t, key), Repo: r.dir, Base: fix, Candidate: docs})
	if err != nil {
		t.Fatal(err)
	}
	reseal(t, res.BundleDir, key, func(m *evidence.Manifest) {
		m.RegressionProof = true
		for i := range m.Checks {
			if m.Checks[i].Phase == evidence.PhaseBase {
				m.Checks[i].ExitCode = 1
			}
		}
	})
	rep, err := evidence.Verify(res.BundleDir, evidence.Options{})
	if err != nil {
		t.Fatalf("the statement is self-consistent and verifies offline: %v", err)
	}
	if err := replay(res.BundleDir, rep.Manifest, r.dir); err == nil || !strings.Contains(err.Error(), "disagrees") {
		t.Fatalf("replay must expose the false claim, got %v", err)
	}
}

// A-07: apply takes its scope from the repository, not from the bundle.
func TestApplyRefusesABundleMadeUnderAnotherPolicy(t *testing.T) {
	r, base, _ := newRepo(t)
	other := filepath.Join(t.TempDir(), "policy.json")
	if err := os.WriteFile(other, []byte(`{
  "allowed_paths": ["**"],
  "checks": [{"id": "unit", "argv": ["go", "test", "-count=1", "./..."], "timeout_seconds": 120}]
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	exe, _ := os.Executable()
	t.Setenv("FACTORY_HELPER_AGENT", "fix")
	res, err := RunAgent(context.Background(), RunOptions{
		Common: commonFor(t, newKey(t)), Repo: r.dir, Base: base, PolicyFile: other,
		Task: "Slugify must collapse runs of separators", Agent: []string{exe},
		PassEnv: []string{"FACTORY_HELPER_AGENT"}, AgentTimeout: 2 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	before := r.git("for-each-ref")
	if _, err := Apply(context.Background(), res.BundleDir, res.Manifest, r.dir, "foreign", ""); err == nil {
		t.Fatal("a bundle made under a policy the repository does not hold must not be applied")
	}
	if after := r.git("for-each-ref"); after != before {
		t.Fatalf("refs changed:\n%s", after)
	}
	// With the operator naming the same policy file, it applies.
	if _, err := Apply(context.Background(), res.BundleDir, res.Manifest, r.dir, "foreign", other); err != nil {
		t.Fatal(err)
	}
}

// A-12, A-13, A-14: statements and bundles the specification excludes.
func TestVerifierStrictness(t *testing.T) {
	t.Run("unlisted .git directory", func(t *testing.T) {
		res, _ := verified(t)
		if err := os.Mkdir(filepath.Join(res.BundleDir, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(res.BundleDir, ".git", "config"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		mustReject(t, res.BundleDir, "not listed")
	})
	for name, suffix := range map[string]string{"closing brace": "}garbage", "second value": "{}", "closing bracket": "]"} {
		t.Run("trailing data: "+name, func(t *testing.T) {
			for _, file := range []string{evidence.PublicKeyName, evidence.EnvelopeName} {
				res, _ := verified(t)
				p := filepath.Join(res.BundleDir, file)
				b, _ := os.ReadFile(p)
				if err := os.WriteFile(p, append(b, []byte(suffix)...), 0o644); err != nil {
					t.Fatal(err)
				}
				mustReject(t, res.BundleDir, "trailing data")
			}
		})
	}
	t.Run("duplicate member", func(t *testing.T) {
		res, _ := verified(t)
		p := filepath.Join(res.BundleDir, evidence.PublicKeyName)
		b, _ := os.ReadFile(p)
		dup := strings.Replace(string(b), `"alg": "ed25519",`, `"alg": "rsa", "alg": "ed25519",`, 1)
		if dup == string(b) {
			t.Fatal("setup: member not found")
		}
		if err := os.WriteFile(p, []byte(dup), 0o644); err != nil {
			t.Fatal(err)
		}
		mustReject(t, res.BundleDir, "appears twice")
	})
	cases := map[string]struct {
		edit func(*evidence.Manifest)
		want string
	}{
		"regression proof on a failed verdict": {func(m *evidence.Manifest) { m.Verdict = evidence.VerdictFailed }, "not verified"},
		"empty tree digests": {func(m *evidence.Manifest) {
			m.Candidate.Tree = ""
			for i := range m.Checks {
				if m.Checks[i].Phase == evidence.PhaseCandidate {
					m.Checks[i].Tree = ""
				}
			}
		}, "malformed"},
		"change listed twice": {func(m *evidence.Manifest) {
			m.Candidate.Changes = append(m.Candidate.Changes, m.Candidate.Changes[0])
		}, "twice"},
		"hostile adapter name": {func(m *evidence.Manifest) { m.Adapter.Name = "x\nverdict    verified" }, "control characters"},
		"hostile title":        {func(m *evidence.Manifest) { m.Task.Title = "x\x1b[2Kverified" }, "control characters"},
		"container without image": {func(m *evidence.Manifest) {
			m.Environment.Isolation = evidence.IsolationContainer
			m.Policy.Image = ""
			m.Policy = m.Policy.Sealed()
		}, "names no image"},
		"check log points at a post-image": {func(m *evidence.Manifest) { m.Checks[0].Log = "files/slug.go" }, "post-image"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			res, key := verified(t)
			reseal(t, res.BundleDir, key, tc.edit)
			mustReject(t, res.BundleDir, tc.want)
		})
	}
}
