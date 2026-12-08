// Package evidence writes, signs and verifies evidence bundles as specified
// in docs/spec/evidence-v0.md.
package evidence

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Nonnotech/NonnoFactory/internal/adapter"
	"github.com/Nonnotech/NonnoFactory/internal/policy"
	"github.com/Nonnotech/NonnoFactory/internal/workspace"
)

// Schema is the identifier of the bundle format this package implements.
const Schema = "nonnofactory.evidence/v0"

const (
	manifestName = "manifest.json"
	sigName      = "manifest.sig"

	VerdictVerified = "verified"
	VerdictFailed   = "failed"

	ClassFixture = "fixture"
	ClassLive    = "live"

	PhaseBase      = "base"
	PhaseCandidate = "candidate"
)

type Tool struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type Task struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type Source struct {
	Kind      string `json:"kind"`
	ID        string `json:"id"`
	BaseTree  string `json:"base_tree"`
	GitCommit string `json:"git_commit"`
}

type Change struct {
	Path   string `json:"path"`
	Status string `json:"status"` // added | modified | deleted
	SHA256 string `json:"sha256"`
}

type Candidate struct {
	Tree    string   `json:"tree"`
	Changes []Change `json:"changes"`
}

type CheckResult struct {
	ID           string   `json:"id"`
	Phase        string   `json:"phase"`
	Tree         string   `json:"tree"`
	Argv         []string `json:"argv"`
	ExitCode     int      `json:"exit_code"`
	TimedOut     bool     `json:"timed_out"`
	DurationMS   int64    `json:"duration_ms"`
	Log          string   `json:"log"`
	LogTruncated bool     `json:"log_truncated"`
}

// Passed reports whether the check ran to completion and succeeded.
func (c CheckResult) Passed() bool { return c.ExitCode == 0 && !c.TimedOut }

type Environment struct {
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	Runtime   string `json:"runtime"`
	Isolation string `json:"isolation"`
}

type Artifact struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Manifest is the signed statement of a bundle.
type Manifest struct {
	Schema          string        `json:"schema"`
	RunID           string        `json:"run_id"`
	CreatedAt       string        `json:"created_at"`
	Tool            Tool          `json:"tool"`
	EvidenceClass   string        `json:"evidence_class"`
	Task            Task          `json:"task"`
	Source          Source        `json:"source"`
	Adapter         adapter.Info  `json:"adapter"`
	Policy          policy.Policy `json:"policy"`
	Candidate       Candidate     `json:"candidate"`
	Checks          []CheckResult `json:"checks"`
	RegressionProof bool          `json:"regression_proof"`
	Environment     Environment   `json:"environment"`
	Verdict         string        `json:"verdict"`
	Artifacts       []Artifact    `json:"artifacts"`
}

type signature struct {
	Alg       string `json:"alg"`
	KeyID     string `json:"key_id"`
	PublicKey string `json:"public_key"`
	Signature string `json:"signature"`
}

// KeyID returns the identifier of a public key.
func KeyID(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// LoadOrCreateKey reads the signing key at path, creating it on first use.
func LoadOrCreateKey(path string) (ed25519.PrivateKey, error) {
	if b, err := os.ReadFile(path); err == nil {
		seed, err := hex.DecodeString(strings.TrimSpace(string(b)))
		if err != nil || len(seed) != ed25519.SeedSize {
			return nil, fmt.Errorf("signing key %s is malformed", path)
		}
		return ed25519.NewKeyFromSeed(seed), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, []byte(hex.EncodeToString(seed)+"\n"), 0o600); err != nil {
		return nil, err
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// Write creates the bundle directory dir, which must not exist, from the
// manifest and the given artifact files. It fills in m.Artifacts and signs.
func Write(dir string, m *Manifest, files map[string][]byte, key ed25519.PrivateKey) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		return err
	}
	m.Artifacts = m.Artifacts[:0]
	for p, b := range files {
		if err := policy.ValidRelPath(p); err != nil {
			return err
		}
		target := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, b, 0o644); err != nil {
			return err
		}
		m.Artifacts = append(m.Artifacts, Artifact{Path: p, SHA256: workspace.HashBytes(b), Size: int64(len(b))})
	}
	sort.Slice(m.Artifacts, func(i, j int) bool { return m.Artifacts[i].Path < m.Artifacts[j].Path })
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(filepath.Join(dir, manifestName), raw, 0o644); err != nil {
		return err
	}
	return Sign(dir, key)
}

// Sign writes manifest.sig for the manifest currently in dir.
func Sign(dir string, key ed25519.PrivateKey) error {
	raw, err := os.ReadFile(filepath.Join(dir, manifestName))
	if err != nil {
		return err
	}
	pub := key.Public().(ed25519.PublicKey)
	sig, err := json.MarshalIndent(signature{
		Alg:       "ed25519",
		KeyID:     KeyID(pub),
		PublicKey: base64.StdEncoding.EncodeToString(pub),
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(key, raw)),
	}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, sigName), append(sig, '\n'), 0o644)
}

// Options controls verification.
type Options struct {
	// TrustedKey, when set, is the key id the bundle must be signed with.
	TrustedKey string
}

// Report is the result of a successful verification.
type Report struct {
	Manifest     *Manifest
	KeyID        string
	SignerPinned bool // false: integrity only, origin not established
}

// Verify checks a bundle offline against every rule in section 5 of the
// specification. It runs nothing.
func Verify(dir string, opts Options) (*Report, error) {
	raw, err := os.ReadFile(filepath.Join(dir, manifestName))
	if err != nil {
		return nil, fmt.Errorf("read manifest: %w", err)
	}
	sigRaw, err := os.ReadFile(filepath.Join(dir, sigName))
	if err != nil {
		return nil, fmt.Errorf("read signature: %w", err)
	}
	var sig signature
	if err := strictJSON(sigRaw, &sig); err != nil {
		return nil, fmt.Errorf("signature file: %w", err)
	}
	if sig.Alg != "ed25519" {
		return nil, fmt.Errorf("unsupported signature algorithm %q", sig.Alg)
	}
	pub, err := base64.StdEncoding.DecodeString(sig.PublicKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return nil, errors.New("signature file: malformed public key")
	}
	sigBytes, err := base64.StdEncoding.DecodeString(sig.Signature)
	if err != nil {
		return nil, errors.New("signature file: malformed signature")
	}
	keyID := KeyID(pub)
	if sig.KeyID != keyID {
		return nil, errors.New("signature file: key_id does not match public_key")
	}
	if !ed25519.Verify(pub, raw, sigBytes) {
		return nil, errors.New("signature does not match manifest.json")
	}
	if opts.TrustedKey != "" && opts.TrustedKey != keyID {
		return nil, fmt.Errorf("signed by %s, expected trusted key %s", keyID, opts.TrustedKey)
	}

	var m Manifest
	if err := strictJSON(raw, &m); err != nil {
		return nil, fmt.Errorf("manifest: %w", err)
	}
	if m.Schema != Schema {
		return nil, fmt.Errorf("unknown schema %q", m.Schema)
	}
	if err := verifyArtifacts(dir, &m); err != nil {
		return nil, err
	}
	if err := verifyClaims(&m); err != nil {
		return nil, err
	}
	return &Report{Manifest: &m, KeyID: keyID, SignerPinned: opts.TrustedKey != ""}, nil
}

func strictJSON(b []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func verifyArtifacts(dir string, m *Manifest) error {
	onDisk, err := workspace.Files(dir)
	if err != nil {
		return err
	}
	delete(onDisk, manifestName)
	delete(onDisk, sigName)
	seen := map[string]bool{}
	for _, a := range m.Artifacts {
		if err := policy.ValidRelPath(a.Path); err != nil {
			return fmt.Errorf("artifact: %w", err)
		}
		if seen[a.Path] {
			return fmt.Errorf("artifact %s is listed twice", a.Path)
		}
		seen[a.Path] = true
		got, ok := onDisk[a.Path]
		if !ok {
			return fmt.Errorf("artifact %s is missing", a.Path)
		}
		if got != a.SHA256 {
			return fmt.Errorf("artifact %s does not match its digest", a.Path)
		}
		st, err := os.Stat(filepath.Join(dir, filepath.FromSlash(a.Path)))
		if err != nil {
			return err
		}
		if st.Size() != a.Size {
			return fmt.Errorf("artifact %s does not match its size", a.Path)
		}
	}
	for p := range onDisk {
		if !seen[p] {
			return fmt.Errorf("file %s is not listed in the manifest", p)
		}
	}
	return nil
}

func equalArgv(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func verifyClaims(m *Manifest) error {
	if m.Policy.Digest != m.Policy.ComputeDigest() {
		return errors.New("policy digest does not match policy contents")
	}
	artifacts := map[string]string{}
	for _, a := range m.Artifacts {
		artifacts[a.Path] = a.SHA256
	}
	for _, c := range m.Candidate.Changes {
		if err := m.Policy.PathAllowed(c.Path); err != nil {
			return fmt.Errorf("change out of scope: %w", err)
		}
		switch c.Status {
		case "added", "modified":
			if got, ok := artifacts["files/"+c.Path]; !ok || got != c.SHA256 {
				return fmt.Errorf("post-image of %s is missing or does not match", c.Path)
			}
		case "deleted":
			if c.SHA256 != "" {
				return fmt.Errorf("deleted file %s must not carry a digest", c.Path)
			}
		default:
			return fmt.Errorf("change %s has unknown status %q", c.Path, c.Status)
		}
	}
	if m.Adapter.Kind == adapter.KindFixture && m.EvidenceClass != ClassFixture {
		return errors.New("a deterministic fixture adapter cannot produce live evidence")
	}
	if m.EvidenceClass != ClassFixture && m.EvidenceClass != ClassLive {
		return fmt.Errorf("unknown evidence class %q", m.EvidenceClass)
	}
	recorded := map[string]bool{}
	for _, c := range m.Checks {
		if c.Phase != PhaseBase && c.Phase != PhaseCandidate {
			return fmt.Errorf("check %s has unknown phase %q", c.ID, c.Phase)
		}
		key := c.Phase + "/" + c.ID
		if recorded[key] {
			return fmt.Errorf("check %s is recorded twice", key)
		}
		recorded[key] = true
		if _, ok := artifacts[c.Log]; !ok {
			return fmt.Errorf("log of check %s is not in the bundle", key)
		}
	}

	switch m.Verdict {
	case VerdictVerified:
		if len(m.Policy.Checks) == 0 {
			return errors.New("verified with an empty expected check set")
		}
		for _, want := range m.Policy.Checks {
			if err := hasPassingCheck(m, want); err != nil {
				return err
			}
		}
	case VerdictFailed:
	default:
		return fmt.Errorf("unknown verdict %q", m.Verdict)
	}

	if m.RegressionProof {
		red := false
		for _, c := range m.Checks {
			if c.Phase == PhaseBase && c.Tree == m.Source.BaseTree && c.ExitCode != 0 && !c.TimedOut {
				red = true
			}
		}
		if !red {
			return errors.New("regression proof claimed without a failing base check")
		}
	}
	return nil
}

func hasPassingCheck(m *Manifest, want policy.Check) error {
	for _, c := range m.Checks {
		if c.Phase != PhaseCandidate || c.ID != want.ID {
			continue
		}
		if c.Tree != m.Candidate.Tree {
			return fmt.Errorf("check %s ran on %s, not on the candidate", c.ID, c.Tree)
		}
		if !equalArgv(c.Argv, want.Argv) {
			return fmt.Errorf("check %s ran a command other than the policy command", c.ID)
		}
		if !c.Passed() {
			return fmt.Errorf("check %s did not pass but the verdict is verified", c.ID)
		}
		return nil
	}
	return fmt.Errorf("expected check %s is missing", want.ID)
}
