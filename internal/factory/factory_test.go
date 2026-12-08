package factory

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Nonnotech/NonnoFactory/internal/adapter"
	"github.com/Nonnotech/NonnoFactory/internal/evidence"
	"github.com/Nonnotech/NonnoFactory/internal/fixture"
	"github.com/Nonnotech/NonnoFactory/internal/workspace"
)

// These tests run the real flow, including `go test` on the fixture.

func newKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// cacheDir is one build cache shared by the tests in this package, to keep
// them fast. Production runs use a fresh cache per run.
var cacheDir = sync.OnceValue(func() string {
	dir, err := os.MkdirTemp("", "nonnofactory-testcache-")
	if err != nil {
		panic(err)
	}
	return dir
})

func TestMain(m *testing.M) {
	code := m.Run()
	os.RemoveAll(cacheDir())
	os.RemoveAll(sharedDir)
	os.Exit(code)
}

func runDemo(t *testing.T, ad adapter.Adapter) (*Result, ed25519.PrivateKey, error) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain not on PATH")
	}
	fx, err := fixture.Get("slugify")
	if err != nil {
		t.Fatal(err)
	}
	key := newKey(t)
	res, err := Run(context.Background(), Options{
		Fixture: fx, Adapter: ad, OutDir: t.TempDir(), Key: key, Version: "test", CacheDir: cacheDir(),
	})
	return res, key, err
}

var (
	sharedOnce sync.Once
	sharedDir  string
	sharedRes  *Result
	sharedKey  ed25519.PrivateKey
)

// verified returns a private copy of one verified bundle. The flow runs once;
// each test gets its own copy to tamper with.
func verified(t *testing.T) (*Result, ed25519.PrivateKey) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain not on PATH")
	}
	sharedOnce.Do(func() {
		fx, _ := fixture.Get("slugify")
		_, sharedKey, _ = ed25519.GenerateKey(nil)
		sharedDir, _ = os.MkdirTemp("", "nonnofactory-shared-")
		sharedRes, _ = Run(context.Background(), Options{
			Fixture: fx, OutDir: sharedDir, Key: sharedKey, Version: "test", CacheDir: cacheDir(),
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

func rewriteManifest(t *testing.T, dir string, key ed25519.PrivateKey, edit func(*evidence.Manifest)) {
	t.Helper()
	path := filepath.Join(dir, "manifest.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m evidence.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	edit(&m)
	raw, _ = json.MarshalIndent(&m, "", "  ")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if key != nil {
		if err := evidence.Sign(dir, key); err != nil {
			t.Fatal(err)
		}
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
	if err := Replay(context.Background(), res.BundleDir, rep.Manifest, nil); err != nil {
		t.Fatalf("replay: %v", err)
	}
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
	t.Run("manifest without re-signing", func(t *testing.T) {
		res, _ := verified(t)
		rewriteManifest(t, res.BundleDir, nil, func(m *evidence.Manifest) { m.EvidenceClass = evidence.ClassLive })
		mustReject(t, res.BundleDir, "signature does not match")
	})
	t.Run("extra file", func(t *testing.T) {
		res, _ := verified(t)
		if err := os.WriteFile(filepath.Join(res.BundleDir, "extra.txt"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		mustReject(t, res.BundleDir, "not listed in the manifest")
	})
	t.Run("re-signed by another key", func(t *testing.T) {
		res, _ := verified(t)
		if err := evidence.Sign(res.BundleDir, newKey(t)); err != nil {
			t.Fatal(err)
		}
		if _, err := evidence.Verify(res.BundleDir, evidence.Options{TrustedKey: res.KeyID}); err == nil ||
			!strings.Contains(err.Error(), "expected trusted key") {
			t.Fatalf("want trusted key mismatch, got %v", err)
		}
	})
}

// Claims a signer could make dishonestly are still rejected (AT-10, AT-11).
func TestDishonestButValidlySignedManifestIsRejected(t *testing.T) {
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
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, key := verified(t)
			rewriteManifest(t, res.BundleDir, key, c.edit)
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
			fx, _ := fixture.Get("slugify")
			if _, err := exec.LookPath("go"); err != nil {
				t.Skip("go toolchain not on PATH")
			}
			out := t.TempDir()
			_, err := Run(context.Background(), Options{
				Fixture: fx, Adapter: funcAdapter(propose), OutDir: out, Key: newKey(t), Version: "test", CacheDir: cacheDir(),
			})
			if !errors.Is(err, ErrScope) {
				t.Fatalf("want ErrScope, got %v", err)
			}
			if entries, _ := os.ReadDir(out); len(entries) != 0 {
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
// even when the manifest is re-signed to match it.
func TestReplayCatchesSwappedPostImage(t *testing.T) {
	res, key := verified(t)
	evil := []byte("package slug\n\nfunc Slugify(string) string { return \"\" }\n")
	if err := os.WriteFile(filepath.Join(res.BundleDir, "files", "slug.go"), evil, 0o644); err != nil {
		t.Fatal(err)
	}
	rewriteManifest(t, res.BundleDir, key, func(m *evidence.Manifest) {
		h := workspace.HashBytes(evil)
		m.Candidate.Changes[0].SHA256 = h
		for i := range m.Artifacts {
			if m.Artifacts[i].Path == "files/slug.go" {
				m.Artifacts[i].SHA256, m.Artifacts[i].Size = h, int64(len(evil))
			}
		}
	})
	rep, err := evidence.Verify(res.BundleDir, evidence.Options{})
	if err != nil {
		t.Fatalf("offline verification cannot see this lie: %v", err)
	}
	err = Replay(context.Background(), res.BundleDir, rep.Manifest, nil)
	if err == nil || !strings.Contains(err.Error(), "rebuilt candidate") {
		t.Fatalf("replay must reject the rebuilt tree, got %v", err)
	}
}
