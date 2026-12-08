package factory

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Nonnotech/NonnoFactory/internal/adapter"
	"github.com/Nonnotech/NonnoFactory/internal/evidence"
	"github.com/Nonnotech/NonnoFactory/internal/fixture"
	"github.com/Nonnotech/NonnoFactory/internal/policy"
	"github.com/Nonnotech/NonnoFactory/internal/runlog"
	"github.com/Nonnotech/NonnoFactory/internal/runner"
	"github.com/Nonnotech/NonnoFactory/internal/workspace"
)

// These tests run the real flow, including `go test` on the fixture.

// cacheDir is one build cache shared by the tests in this package, to keep
// them fast. Production runs use a fresh cache per run.
var cacheDir = sync.OnceValue(func() string {
	dir, err := os.MkdirTemp("", "nonnofactory-testcache-")
	if err != nil {
		panic(err)
	}
	return dir
})

var (
	sharedOnce sync.Once
	sharedDir  string
	sharedRes  *Result
	sharedKey  ed25519.PrivateKey
)

func TestMain(m *testing.M) {
	if mode := os.Getenv("FACTORY_HELPER_AGENT"); mode != "" {
		os.Exit(agentMain(mode)) // this binary is being run as a fake agent
	}
	code := m.Run()
	os.RemoveAll(cacheDir())
	os.RemoveAll(sharedDir)
	os.Exit(code)
}

func needGo(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain not on PATH")
	}
}

func newKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func commonFor(t *testing.T, key ed25519.PrivateKey) Common {
	return Common{OutDir: t.TempDir(), Key: key, Version: "test", CacheDir: cacheDir()}
}

func slugify(t *testing.T) fixture.Fixture {
	t.Helper()
	fx, err := fixture.Get("slugify")
	if err != nil {
		t.Fatal(err)
	}
	return fx
}

func runDemo(t *testing.T, ad adapter.Adapter) (*Result, ed25519.PrivateKey, error) {
	t.Helper()
	needGo(t)
	key := newKey(t)
	res, err := Run(context.Background(), Options{Common: commonFor(t, key), Fixture: slugify(t), Adapter: ad})
	return res, key, err
}

// verified returns a private copy of one verified bundle. The flow runs once;
// each test gets its own copy to tamper with.
func verified(t *testing.T) (*Result, ed25519.PrivateKey) {
	t.Helper()
	needGo(t)
	sharedOnce.Do(func() {
		fx, _ := fixture.Get("slugify")
		_, sharedKey, _ = ed25519.GenerateKey(nil)
		sharedDir, _ = os.MkdirTemp("", "nonnofactory-shared-")
		sharedRes, _ = Run(context.Background(), Options{
			Common:  Common{OutDir: sharedDir, Key: sharedKey, Version: "test", CacheDir: cacheDir()},
			Fixture: fx,
		})
	})
	if sharedRes == nil || sharedRes.Manifest.Verdict != evidence.VerdictVerified {
		t.Fatal("the shared demo run did not produce a verified bundle")
	}
	dir := filepath.Join(t.TempDir(), "bundle")
	if err := workspace.Copy(sharedRes.BundleDir, dir); err != nil {
		t.Fatal(err)
	}
	res := *sharedRes
	res.BundleDir = dir
	return &res, sharedKey
}

type funcAdapter func(dir string) error

func (funcAdapter) Info() adapter.Info { return adapter.Info{Name: "test", Kind: "test"} }
func (f funcAdapter) Propose(_ context.Context, _ adapter.Task, dir string) error {
	return f(dir)
}

// reseal edits the predicate of a bundle and signs it again with key: what a
// dishonest holder of the signing key could do.
func reseal(t *testing.T, dir string, key ed25519.PrivateKey, edit func(*evidence.Manifest)) {
	t.Helper()
	rep, err := evidence.Verify(dir, evidence.Options{})
	if err != nil {
		t.Fatal(err)
	}
	edit(rep.Manifest)
	if err := evidence.Seal(dir, rep.Manifest, key); err != nil {
		t.Fatal(err)
	}
}

func mustReject(t *testing.T, dir, wantSubstring string) {
	t.Helper()
	_, err := evidence.Verify(dir, evidence.Options{})
	if err == nil {
		t.Fatalf("bundle was accepted, want rejection containing %q", wantSubstring)
	}
	if !strings.Contains(err.Error(), wantSubstring) {
		t.Fatalf("rejected with %q, want it to contain %q", err, wantSubstring)
	}
}

func replay(dir string, m *evidence.Manifest, repo string) error {
	return Replay(context.Background(), dir, m, ReplayOptions{Common: Common{CacheDir: cacheDir()}, Repo: repo, SignerPinned: true})
}

// AT-01, AT-02: red on base, green on candidate, bundle verifies offline and replays.
func TestRedGreenVerifyReplay(t *testing.T) {
	res, _ := verified(t)
	m := res.Manifest
	if m.EvidenceClass != evidence.ClassFixture {
		t.Errorf("deterministic adapter must yield fixture evidence, got %s", m.EvidenceClass)
	}
	var base, cand evidence.CheckResult
	for _, c := range m.Checks {
		if c.Phase == evidence.PhaseBase {
			base = c
		} else {
			cand = c
		}
	}
	if base.ExitCode == 0 || base.Tree != m.Source.BaseTree {
		t.Errorf("base check must fail on the base tree: %+v", base)
	}
	if !cand.Passed() || cand.Tree != m.Candidate.Tree {
		t.Errorf("candidate check must pass on the candidate tree: %+v", cand)
	}
	log, _ := os.ReadFile(filepath.Join(res.BundleDir, base.Log))
	if !strings.Contains(string(log), "FAIL") {
		t.Errorf("base log does not show a real test failure:\n%s", log)
	}

	rep, err := evidence.Verify(res.BundleDir, evidence.Options{TrustedKey: res.KeyID})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.SignerPinned {
		t.Error("signer must be reported as pinned")
	}
	if rep, _ := evidence.Verify(res.BundleDir, evidence.Options{}); rep == nil || rep.SignerPinned {
		t.Error("without a trusted key the signer must be reported as not pinned")
	}
	if _, err := evidence.Verify(res.BundleDir, evidence.Options{RequireIsolation: evidence.IsolationContainer}); err == nil {
		t.Error("process evidence must not satisfy a container requirement")
	}
	if err := replay(res.BundleDir, rep.Manifest, ""); err != nil {
		t.Fatalf("replay: %v", err)
	}
}

// The envelope is standard DSSE carrying an in-toto Statement, so tools that
// know nothing about NonnoFactory can read what the evidence is about.
func TestEnvelopeIsStandardDSSEWithInTotoStatement(t *testing.T) {
	res, _ := verified(t)
	raw, err := os.ReadFile(filepath.Join(res.BundleDir, evidence.EnvelopeName))
	if err != nil {
		t.Fatal(err)
	}
	var env struct {
		PayloadType string `json:"payloadType"`
		Payload     string `json:"payload"`
		Signatures  []struct {
			KeyID string `json:"keyid"`
			Sig   string `json:"sig"`
		} `json:"signatures"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatal(err)
	}
	if env.PayloadType != "application/vnd.in-toto+json" || len(env.Signatures) != 1 {
		t.Fatalf("unexpected envelope: %+v", env)
	}
	payload, err := base64.StdEncoding.DecodeString(env.Payload)
	if err != nil {
		t.Fatal(err)
	}
	// Verify the signature with nothing but the standard library and the
	// DSSE pre-authentication encoding written out by hand.
	pae := []byte("DSSEv1 28 application/vnd.in-toto+json " + itoa(len(payload)) + " " + string(payload))
	sig, _ := base64.StdEncoding.DecodeString(env.Signatures[0].Sig)
	if !ed25519.Verify(sharedKey.Public().(ed25519.PublicKey), pae, sig) {
		t.Fatal("signature is not a DSSE signature over the payload")
	}
	var st struct {
		Type    string `json:"_type"`
		Subject []struct {
			Name   string            `json:"name"`
			Digest map[string]string `json:"digest"`
		} `json:"subject"`
		PredicateType string `json:"predicateType"`
	}
	if err := json.Unmarshal(payload, &st); err != nil {
		t.Fatal(err)
	}
	if st.Type != "https://in-toto.io/Statement/v1" || st.PredicateType != evidence.PredicateType {
		t.Fatalf("unexpected statement header: %+v", st)
	}
	if len(st.Subject) != 2 || st.Subject[0].Name != "candidate" || st.Subject[1].Name != "slug.go" {
		t.Fatalf("subjects must be the candidate and its post-images: %+v", st.Subject)
	}
	post, _ := os.ReadFile(filepath.Join(res.BundleDir, "files", "slug.go"))
	if "sha256:"+st.Subject[1].Digest["sha256"] != workspace.HashBytes(post) {
		t.Error("post-image subject digest must be the plain sha256 of the file")
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// AT-03: any tampering is rejected with a specific reason.
func TestTamperedBundleIsRejected(t *testing.T) {
	t.Run("artifact content", func(t *testing.T) {
		res, _ := verified(t)
		p := filepath.Join(res.BundleDir, "checks", "candidate-unit.log")
		if err := os.WriteFile(p, []byte("ok\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		mustReject(t, res.BundleDir, "does not match its digest")
	})
	t.Run("statement edited without the key", func(t *testing.T) {
		res, _ := verified(t)
		p := filepath.Join(res.BundleDir, evidence.EnvelopeName)
		raw, _ := os.ReadFile(p)
		var env map[string]any
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatal(err)
		}
		payload, _ := base64.StdEncoding.DecodeString(env["payload"].(string))
		edited := strings.Replace(string(payload), `"evidence_class":"fixture"`, `"evidence_class":"live"`, 1)
		if edited == string(payload) {
			t.Fatal("test did not change the payload")
		}
		env["payload"] = base64.StdEncoding.EncodeToString([]byte(edited))
		raw, _ = json.Marshal(env)
		if err := os.WriteFile(p, raw, 0o644); err != nil {
			t.Fatal(err)
		}
		mustReject(t, res.BundleDir, "signature does not match")
	})
	t.Run("extra file", func(t *testing.T) {
		res, _ := verified(t)
		if err := os.WriteFile(filepath.Join(res.BundleDir, "extra.txt"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		mustReject(t, res.BundleDir, "not listed in the statement")
	})
	t.Run("re-signed by another key", func(t *testing.T) {
		res, _ := verified(t)
		reseal(t, res.BundleDir, newKey(t), func(*evidence.Manifest) {})
		if _, err := evidence.Verify(res.BundleDir, evidence.Options{TrustedKey: res.KeyID}); err == nil ||
			!strings.Contains(err.Error(), "expected trusted key") {
			t.Fatalf("want trusted key mismatch, got %v", err)
		}
	})
	t.Run("public key swapped", func(t *testing.T) {
		res, _ := verified(t)
		other := filepath.Join(t.TempDir(), "other")
		os.Mkdir(other, 0o755)
		if err := evidence.Seal(other, res.Manifest, newKey(t)); err != nil {
			t.Fatal(err)
		}
		pk, _ := os.ReadFile(filepath.Join(other, evidence.PublicKeyName))
		os.WriteFile(filepath.Join(res.BundleDir, evidence.PublicKeyName), pk, 0o644)
		mustReject(t, res.BundleDir, "signature does not match")
	})
}

// Claims a signer could make dishonestly are still rejected (AT-10, AT-11).
func TestDishonestButValidlySignedStatementIsRejected(t *testing.T) {
	cases := []struct {
		name, want string
		edit       func(*evidence.Manifest)
	}{
		{"missing expected check", "expected check unit is missing", func(m *evidence.Manifest) {
			m.Checks = m.Checks[:1] // keep only the base check
		}},
		{"check ran on another tree", "not on the candidate", func(m *evidence.Manifest) {
			m.Checks[1].Tree = m.Source.BaseTree
		}},
		{"failed check called verified", "did not pass", func(m *evidence.Manifest) {
			m.Checks[1].ExitCode = 1
		}},
		{"timed out check called verified", "did not pass", func(m *evidence.Manifest) {
			m.Checks[1].TimedOut = true
		}},
		{"different command", "other than the policy command", func(m *evidence.Manifest) {
			m.Checks[1].Argv = []string{"true"}
		}},
		{"policy edited", "policy digest", func(m *evidence.Manifest) {
			m.Policy.AllowedPaths = append(m.Policy.AllowedPaths, "slug_test.go")
		}},
		{"fixture passed off as live", "cannot produce live evidence", func(m *evidence.Manifest) {
			m.EvidenceClass = evidence.ClassLive
		}},
		{"change outside scope", "out of scope", func(m *evidence.Manifest) {
			m.Candidate.Changes[0].Path = "slug_test.go"
		}},
		{"failing duplicate hidden behind a pass", "recorded twice", func(m *evidence.Manifest) {
			dup := m.Checks[1]
			dup.ExitCode = 1
			m.Checks = append(m.Checks, dup)
		}},
		{"regression proof without red", "without a failing base check", func(m *evidence.Manifest) {
			m.Checks[0].ExitCode = 0
		}},
		{"fixture claiming a commit", "cannot name git commits", func(m *evidence.Manifest) {
			m.Candidate.GitCommit = strings.Repeat("a", 40)
		}},
		{"invented isolation", "unknown isolation", func(m *evidence.Manifest) {
			m.Environment.Isolation = "vm"
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, key := verified(t)
			reseal(t, res.BundleDir, key, c.edit)
			mustReject(t, res.BundleDir, c.want)
		})
	}
}

// AT-08: a proposal outside scope is rejected and leaves no bundle.
func TestScopeViolationWritesNoEvidence(t *testing.T) {
	cases := map[string]func(dir string) error{
		"edits the test": func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "slug_test.go"), []byte("package slug\n"), 0o644)
		},
		"deletes the test": func(dir string) error {
			return os.Remove(filepath.Join(dir, "slug_test.go"))
		},
		"adds an unlisted file": func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "extra.go"), []byte("package slug\n"), 0o644)
		},
	}
	for name, propose := range cases {
		t.Run(name, func(t *testing.T) {
			needGo(t)
			c := commonFor(t, newKey(t))
			_, err := Run(context.Background(), Options{Common: c, Fixture: slugify(t), Adapter: funcAdapter(propose)})
			if !errors.Is(err, ErrScope) {
				t.Fatalf("want ErrScope, got %v", err)
			}
			if entries, _ := os.ReadDir(c.OutDir); len(entries) != 0 {
				t.Fatalf("no bundle may be written, found %d entries", len(entries))
			}
		})
	}
}

// A change that stays in scope but does not fix the bug is recorded as failed.
func TestWrongFixIsRecordedAsFailed(t *testing.T) {
	res, _, err := runDemo(t, funcAdapter(func(dir string) error {
		p := filepath.Join(dir, "slug.go")
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(p, append(b, []byte("\n// no real change\n")...), 0o644)
	}))
	if err != nil {
		t.Fatal(err)
	}
	if res.Manifest.Verdict != evidence.VerdictFailed {
		t.Fatalf("verdict = %s, want failed", res.Manifest.Verdict)
	}
	if res.Manifest.EvidenceClass != evidence.ClassLive {
		t.Errorf("non-fixture adapter must not be classed as fixture")
	}
	rep, err := evidence.Verify(res.BundleDir, evidence.Options{})
	if err != nil {
		t.Fatalf("a failed bundle is still a well-formed bundle: %v", err)
	}
	if rep.Manifest.Verdict != evidence.VerdictFailed {
		t.Fatal("verdict must stay failed")
	}
}

// Replay rebuilds from the trusted fixture: a swapped post-image is caught
// even when the statement is re-signed to match it.
func TestReplayCatchesSwappedPostImage(t *testing.T) {
	res, key := verified(t)
	evil := []byte("package slug\n\nfunc Slugify(string) string { return \"\" }\n")
	if err := os.WriteFile(filepath.Join(res.BundleDir, "files", "slug.go"), evil, 0o644); err != nil {
		t.Fatal(err)
	}
	// Verify refuses the bundle as it stands, so build the lie from the
	// original manifest instead of reading it back.
	m := *res.Manifest
	m.Candidate.Changes = []evidence.Change{{Path: "slug.go", Status: "modified", SHA256: workspace.HashBytes(evil)}}
	m.Artifacts = append([]evidence.ResourceDescriptor{}, m.Artifacts...)
	for i := range m.Artifacts {
		if m.Artifacts[i].Name == "files/slug.go" {
			m.Artifacts[i].Digest = map[string]string{"sha256": strings.TrimPrefix(workspace.HashBytes(evil), "sha256:")}
		}
	}
	if err := evidence.Seal(res.BundleDir, &m, key); err != nil {
		t.Fatal(err)
	}
	rep, err := evidence.Verify(res.BundleDir, evidence.Options{})
	if err != nil {
		t.Fatalf("offline verification cannot see this lie: %v", err)
	}
	err = replay(res.BundleDir, rep.Manifest, "")
	if err == nil || !strings.Contains(err.Error(), "rebuilt candidate") {
		t.Fatalf("replay must reject the rebuilt tree, got %v", err)
	}
}

// With container isolation the same flow runs with no network, one mounted
// directory and no host environment.
func TestDemoInContainer(t *testing.T) {
	fx := slugify(t)
	if out, err := exec.Command("docker", "image", "inspect", fx.Policy.Image).CombinedOutput(); err != nil {
		reason := "docker or the pinned image is not available: " + strings.TrimSpace(string(out)) + " " + err.Error()
		// CI sets this so that the container path can never be skipped silently.
		if os.Getenv("NONNOFACTORY_REQUIRE_CONTAINER") != "" {
			t.Fatal(reason)
		}
		t.Skip(reason)
	}
	key := newKey(t)
	c := commonFor(t, key)
	c.Isolation = evidence.IsolationContainer
	res, err := Run(context.Background(), Options{Common: c, Fixture: fx})
	if err != nil {
		t.Fatal(err)
	}
	if res.Manifest.Verdict != evidence.VerdictVerified || res.Manifest.Environment.Isolation != evidence.IsolationContainer {
		t.Fatalf("verdict %s, isolation %s", res.Manifest.Verdict, res.Manifest.Environment.Isolation)
	}
	if _, err := evidence.Verify(res.BundleDir, evidence.Options{RequireIsolation: evidence.IsolationContainer}); err != nil {
		t.Fatal(err)
	}
}

// Every outcome is recorded durably, and a rejected run is recorded as
// rejected rather than disappearing.
func TestRunsAreJournaled(t *testing.T) {
	needGo(t)
	j := runlog.Open(t.TempDir())
	c := commonFor(t, newKey(t))
	c.Journal = j
	if _, err := Run(context.Background(), Options{Common: c, Fixture: slugify(t)}); err != nil {
		t.Fatal(err)
	}
	c.OutDir = t.TempDir()
	Run(context.Background(), Options{Common: c, Fixture: slugify(t), Adapter: funcAdapter(func(dir string) error {
		return os.Remove(filepath.Join(dir, "slug_test.go"))
	})})
	recs, _, err := j.List(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	statuses := map[string]int{}
	for _, r := range recs {
		statuses[r.Status]++
	}
	if statuses[runlog.StatusVerified] != 1 || statuses[runlog.StatusRejected] != 1 || len(recs) != 2 {
		t.Fatalf("journal = %v", statuses)
	}
}

// AT-04 end to end: the process is killed in the middle of a check. No
// bundle appears, and the journal reports the run as interrupted.
func TestKilledRunLeavesNoEvidenceAndIsInterrupted(t *testing.T) {
	needGo(t)
	state, out := t.TempDir(), t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// Re-run this test binary as a worker and let the runner kill it, with
	// its whole process tree, shortly after it starts its first check.
	env := append(os.Environ(), "FACTORY_HELPER_STATE="+state, "FACTORY_HELPER_OUT="+out)
	res, err := runner.Run(context.Background(), t.TempDir(),
		[]string{exe, "-test.run", "^TestHelperWorker$"}, 4*time.Second, env)
	if err != nil {
		t.Fatal(err)
	}
	if !res.TimedOut {
		t.Fatalf("the worker finished before it could be killed, so nothing was tested:\n%s", res.Output)
	}
	if entries, _ := os.ReadDir(out); len(entries) != 0 {
		t.Fatalf("a killed run must leave no bundle, found %v", entries)
	}
	j := runlog.Open(state)
	recs, _, err := j.List(time.Now().Add(runlog.StaleAfter + time.Second))
	if err != nil || len(recs) != 1 {
		t.Fatalf("want one journal record, got %v %v", recs, err)
	}
	if recs[0].Status != runlog.StatusInterrupted {
		t.Fatalf("status = %s, want interrupted", recs[0].Status)
	}
}

// TestHelperWorker is the worker process for the test above. It does nothing
// when run as part of the normal suite.
func TestHelperWorker(t *testing.T) {
	state := os.Getenv("FACTORY_HELPER_STATE")
	if state == "" {
		t.Skip("helper for TestKilledRunLeavesNoEvidenceAndIsInterrupted")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// The same fixture, judged by a check that is still running when the
	// worker is killed.
	fx := slugify(t)
	fx.Policy = policy.Policy{
		AllowedPaths: []string{"slug.go"},
		Checks:       []policy.Check{{ID: "unit", Argv: []string{exe, "-test.run", "^TestHelperSleep$"}, TimeoutSeconds: 120}},
		Env:          map[string]string{"FACTORY_HELPER_SLEEP": "1"},
	}.Sealed()
	Run(context.Background(), Options{
		Common:  Common{OutDir: os.Getenv("FACTORY_HELPER_OUT"), Key: newKey(t), Version: "test", Journal: runlog.Open(state)},
		Fixture: fx,
	})
}

// TestHelperSleep is the long-running check used by TestHelperWorker.
func TestHelperSleep(t *testing.T) {
	if os.Getenv("FACTORY_HELPER_SLEEP") == "" {
		t.Skip("helper for TestKilledRunLeavesNoEvidenceAndIsInterrupted")
	}
	time.Sleep(time.Minute)
}
