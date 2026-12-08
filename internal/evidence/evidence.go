// Package evidence writes, signs and verifies evidence bundles as specified
// in docs/spec/evidence-v0.md: an in-toto Statement carried in a DSSE
// envelope, next to the artifacts it describes.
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
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/Nonnotech/NonnoFactory/internal/adapter"
	"github.com/Nonnotech/NonnoFactory/internal/policy"
	"github.com/Nonnotech/NonnoFactory/internal/redact"
	"github.com/Nonnotech/NonnoFactory/internal/workspace"
)

const (
	// StatementType is the in-toto Statement version used.
	StatementType = "https://in-toto.io/Statement/v1"
	// PredicateType identifies the NonnoFactory evidence predicate.
	PredicateType = "https://github.com/Nonnotech/NonnoFactory/blob/main/docs/spec/evidence-v0.md"
	// PayloadType is the DSSE payload type of an in-toto Statement.
	PayloadType = "application/vnd.in-toto+json"
	// TreeDigestAlg names the canonical tree digest in a subject digest set.
	TreeDigestAlg = "nonnofactoryTreeV0"

	EnvelopeName  = "attestation.dsse.json"
	PublicKeyName = "public-key.json"

	VerdictVerified = "verified"
	VerdictFailed   = "failed"

	ClassFixture = "fixture"
	ClassLive    = "live"

	PhaseBase      = "base"
	PhaseCandidate = "candidate"

	IsolationProcess   = "process"
	IsolationContainer = "container"
)

// ResourceDescriptor is the in-toto way of naming a thing by digest.
type ResourceDescriptor struct {
	Name   string            `json:"name"`
	Digest map[string]string `json:"digest"`
}

// Statement is an in-toto v1 Statement with the evidence predicate.
type Statement struct {
	Type          string               `json:"_type"`
	Subject       []ResourceDescriptor `json:"subject"`
	PredicateType string               `json:"predicateType"`
	Predicate     Manifest             `json:"predicate"`
}

type Tool struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type Task struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type Source struct {
	Kind      string `json:"kind"` // fixture | git
	ID        string `json:"id"`
	BaseTree  string `json:"base_tree"`
	GitCommit string `json:"git_commit,omitempty"`
}

type Change struct {
	Path   string `json:"path"`
	Status string `json:"status"` // added | modified | deleted
	SHA256 string `json:"sha256"`
}

type Candidate struct {
	Tree      string   `json:"tree"`
	GitCommit string   `json:"git_commit,omitempty"`
	Changes   []Change `json:"changes"`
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
	Isolation string `json:"isolation"` // process | container
}

// Worker records what is known about the process that produced the change.
// The duration is measured by the factory; the log is the worker's own
// output, redacted, and is not trusted.
type Worker struct {
	DurationMS int64  `json:"duration_ms"`
	Log        string `json:"log"`
}

// Manifest is the evidence predicate.
type Manifest struct {
	RunID           string               `json:"run_id"`
	CreatedAt       string               `json:"created_at"`
	Tool            Tool                 `json:"tool"`
	EvidenceClass   string               `json:"evidence_class"`
	Task            Task                 `json:"task"`
	Source          Source               `json:"source"`
	Adapter         adapter.Info         `json:"adapter"`
	Worker          *Worker              `json:"worker,omitempty"`
	Policy          policy.Policy        `json:"policy"`
	Candidate       Candidate            `json:"candidate"`
	Checks          []CheckResult        `json:"checks"`
	RegressionProof bool                 `json:"regression_proof"`
	Environment     Environment          `json:"environment"`
	Verdict         string               `json:"verdict"`
	Artifacts       []ResourceDescriptor `json:"artifacts"`
}

type envelope struct {
	PayloadType string         `json:"payloadType"`
	Payload     string         `json:"payload"`
	Signatures  []envSignature `json:"signatures"`
}

type envSignature struct {
	KeyID string `json:"keyid"`
	Sig   string `json:"sig"`
}

type publicKey struct {
	Alg       string `json:"alg"`
	KeyID     string `json:"key_id"`
	PublicKey string `json:"public_key"`
}

func hexOf(digest string) string { return strings.TrimPrefix(digest, "sha256:") }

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
	// Write the whole key to a private temporary file, then link it into
	// place. Linking fails if the name exists, so of several first runs
	// exactly one creates the key and the others read it; a crash never
	// leaves half a key under the final name.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".signing-*.tmp")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(hex.EncodeToString(seed) + "\n"); err != nil {
		tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	if err := os.Link(tmp.Name(), path); err != nil {
		if errors.Is(err, os.ErrExist) {
			return LoadOrCreateKey(path)
		}
		return nil, err
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// pae is the DSSE pre-authentication encoding: what is actually signed.
func pae(payloadType string, payload []byte) []byte {
	return append([]byte(fmt.Sprintf("DSSEv1 %d %s %d ", len(payloadType), payloadType, len(payload))), payload...)
}

// subjects derives what the statement is about from the predicate: the
// candidate tree (and commit, when there is one) and each post-image.
func subjects(m *Manifest) []ResourceDescriptor {
	cand := ResourceDescriptor{Name: "candidate", Digest: map[string]string{TreeDigestAlg: hexOf(m.Candidate.Tree)}}
	if m.Candidate.GitCommit != "" {
		cand.Digest["gitCommit"] = m.Candidate.GitCommit
	}
	out := []ResourceDescriptor{cand}
	for _, c := range m.Candidate.Changes {
		if c.Status != "deleted" {
			out = append(out, ResourceDescriptor{Name: c.Path, Digest: map[string]string{"sha256": hexOf(c.SHA256)}})
		}
	}
	return out
}

// Write creates the bundle directory dir, which must not exist, from the
// manifest and the given artifact files. It fills in m.Artifacts and signs.
// The bundle appears atomically: an interrupted write leaves no bundle.
func Write(dir string, m *Manifest, files map[string][]byte, key ed25519.PrivateKey) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	tmp := dir + ".partial"
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	if err := os.Mkdir(tmp, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	m.Artifacts = m.Artifacts[:0]
	for p, b := range files {
		if err := policy.ValidRelPath(p); err != nil {
			return err
		}
		target := filepath.Join(tmp, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, b, 0o644); err != nil {
			return err
		}
		m.Artifacts = append(m.Artifacts, ResourceDescriptor{
			Name: p, Digest: map[string]string{"sha256": hexOf(workspace.HashBytes(b))},
		})
	}
	sort.Slice(m.Artifacts, func(i, j int) bool { return m.Artifacts[i].Name < m.Artifacts[j].Name })
	if err := Seal(tmp, m, key); err != nil {
		return err
	}
	return os.Rename(tmp, dir)
}

// Seal writes the signed envelope and the public key hint for m into dir.
func Seal(dir string, m *Manifest, key ed25519.PrivateKey) error {
	payload, err := json.Marshal(Statement{
		Type: StatementType, Subject: subjects(m), PredicateType: PredicateType, Predicate: *m,
	})
	if err != nil {
		return err
	}
	pub := key.Public().(ed25519.PublicKey)
	env, err := json.MarshalIndent(envelope{
		PayloadType: PayloadType,
		Payload:     base64.StdEncoding.EncodeToString(payload),
		Signatures: []envSignature{{
			KeyID: KeyID(pub),
			Sig:   base64.StdEncoding.EncodeToString(ed25519.Sign(key, pae(PayloadType, payload))),
		}},
	}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, EnvelopeName), append(env, '\n'), 0o644); err != nil {
		return err
	}
	pk, err := json.MarshalIndent(publicKey{
		Alg: "ed25519", KeyID: KeyID(pub), PublicKey: base64.StdEncoding.EncodeToString(pub),
	}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, PublicKeyName), append(pk, '\n'), 0o644)
}

// Options controls verification.
type Options struct {
	// TrustedKey, when set, is the key id the bundle must be signed with.
	TrustedKey string
	// RequireIsolation, when set, is the isolation the checks must have run in.
	RequireIsolation string
}

// Report is the result of a successful verification.
type Report struct {
	Manifest     *Manifest
	KeyID        string
	SignerPinned bool // false: integrity only, origin not established
}

func readEnvelope(dir string) (payload []byte, env envelope, err error) {
	raw, err := os.ReadFile(filepath.Join(dir, EnvelopeName))
	if err != nil {
		return nil, env, fmt.Errorf("read envelope: %w", err)
	}
	if err := strictJSON(raw, &env); err != nil {
		return nil, env, fmt.Errorf("envelope: %w", err)
	}
	if env.PayloadType != PayloadType {
		return nil, env, fmt.Errorf("unsupported payload type %q", env.PayloadType)
	}
	payload, err = b64.DecodeString(env.Payload)
	if err != nil {
		return nil, env, errors.New("envelope: malformed payload")
	}
	return payload, env, nil
}

// Inspect returns the statement of a bundle as indented JSON without
// verifying anything.
func Inspect(dir string) ([]byte, error) {
	payload, _, err := readEnvelope(dir)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, payload, "", "  "); err != nil {
		return nil, err
	}
	return append(buf.Bytes(), '\n'), nil
}

// Verify checks a bundle offline against every rule in section 6 of the
// specification. It runs nothing.
func Verify(dir string, opts Options) (*Report, error) {
	payload, env, err := readEnvelope(dir)
	if err != nil {
		return nil, err
	}
	pkRaw, err := os.ReadFile(filepath.Join(dir, PublicKeyName))
	if err != nil {
		return nil, fmt.Errorf("read public key: %w", err)
	}
	var pk publicKey
	if err := strictJSON(pkRaw, &pk); err != nil {
		return nil, fmt.Errorf("public key file: %w", err)
	}
	if pk.Alg != "ed25519" {
		return nil, fmt.Errorf("unsupported signature algorithm %q", pk.Alg)
	}
	pub, err := b64.DecodeString(pk.PublicKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return nil, errors.New("public key file: malformed public key")
	}
	keyID := KeyID(pub)
	if pk.KeyID != keyID {
		return nil, errors.New("public key file: key_id does not match public_key")
	}
	if opts.TrustedKey != "" && opts.TrustedKey != keyID {
		return nil, fmt.Errorf("signed by %s, expected trusted key %s", keyID, opts.TrustedKey)
	}
	signed := false
	for _, s := range env.Signatures {
		sig, err := b64.DecodeString(s.Sig)
		if s.KeyID == keyID && err == nil && ed25519.Verify(pub, pae(env.PayloadType, payload), sig) {
			signed = true
		}
	}
	if !signed {
		return nil, errors.New("signature does not match the statement")
	}

	var st Statement
	if err := strictJSON(payload, &st); err != nil {
		return nil, fmt.Errorf("statement: %w", err)
	}
	if st.Type != StatementType {
		return nil, fmt.Errorf("unknown statement type %q", st.Type)
	}
	if st.PredicateType != PredicateType {
		return nil, fmt.Errorf("unknown predicate type %q", st.PredicateType)
	}
	m := &st.Predicate
	if !reflect.DeepEqual(st.Subject, subjects(m)) {
		return nil, errors.New("statement subject does not match the candidate in the predicate")
	}
	if err := verifyArtifacts(dir, m); err != nil {
		return nil, err
	}
	if err := verifyClaims(m); err != nil {
		return nil, err
	}
	if opts.RequireIsolation != "" && m.Environment.Isolation != opts.RequireIsolation {
		return nil, fmt.Errorf("checks ran with %q isolation, %q is required", m.Environment.Isolation, opts.RequireIsolation)
	}
	return &Report{Manifest: m, KeyID: keyID, SignerPinned: opts.TrustedKey != ""}, nil
}

func strictJSON(b []byte, v any) error { return policy.StrictJSON(b, v) }

// b64 is strict base64: no line breaks, canonical padding.
var b64 = base64.StdEncoding.Strict()

// MaxArtifactBytes bounds one file of a bundle. A verifier reads bundles
// from strangers and must not be made to read without limit.
const MaxArtifactBytes = 256 << 20

// bundleFiles returns the sha256 of every file under dir. Unlike a source
// tree, a bundle has no exemptions: every directory is walked, and anything
// that is not a regular file is an error.
func bundleFiles(dir string) (map[string]string, error) {
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file", rel)
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		h := sha256.New()
		n, err := io.Copy(h, io.LimitReader(f, MaxArtifactBytes+1))
		if err != nil {
			return err
		}
		if n > MaxArtifactBytes {
			return fmt.Errorf("%s is larger than %d bytes", rel, MaxArtifactBytes)
		}
		out[rel] = "sha256:" + hex.EncodeToString(h.Sum(nil))
		return nil
	})
	return out, err
}

func verifyArtifacts(dir string, m *Manifest) error {
	onDisk, err := bundleFiles(dir)
	if err != nil {
		return err
	}
	delete(onDisk, EnvelopeName)
	delete(onDisk, PublicKeyName)
	seen := map[string]bool{}
	for _, a := range m.Artifacts {
		if err := policy.ValidRelPath(a.Name); err != nil {
			return fmt.Errorf("artifact: %w", err)
		}
		if seen[a.Name] {
			return fmt.Errorf("artifact %s is listed twice", a.Name)
		}
		seen[a.Name] = true
		got, ok := onDisk[a.Name]
		if !ok {
			return fmt.Errorf("artifact %s is missing", a.Name)
		}
		if want, ok := a.Digest["sha256"]; !ok || len(a.Digest) != 1 || hexOf(got) != want {
			return fmt.Errorf("artifact %s does not match its digest", a.Name)
		}
	}
	for p := range onDisk {
		if !seen[p] {
			return fmt.Errorf("file %s is not listed in the statement", p)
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

var digestRE = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

var commitChars = "0123456789abcdef"

func validCommit(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	return strings.Trim(s, commitChars) == ""
}

func verifyClaims(m *Manifest) error {
	if err := m.Policy.Validate(); err != nil {
		return fmt.Errorf("policy: %w", err)
	}
	if m.Policy.Digest != m.Policy.ComputeDigest() {
		return errors.New("policy digest does not match policy contents")
	}
	switch m.Source.Kind {
	case "fixture":
		if m.Source.GitCommit != "" || m.Candidate.GitCommit != "" {
			return errors.New("a fixture source cannot name git commits")
		}
	case "git":
		if !validCommit(m.Source.GitCommit) {
			return errors.New("a git source must name the full base commit id")
		}
		// A candidate produced by a worker has no commit of its own.
		if m.Candidate.GitCommit != "" && !validCommit(m.Candidate.GitCommit) {
			return errors.New("the candidate commit id is malformed")
		}
	default:
		return fmt.Errorf("unknown source kind %q", m.Source.Kind)
	}
	if !digestRE.MatchString(m.Candidate.Tree) || !digestRE.MatchString(m.Source.BaseTree) {
		return errors.New("a tree digest is malformed")
	}
	for _, s := range []string{m.Task.Title, m.Task.ID, m.Adapter.Name, m.Adapter.Kind, m.RunID, m.Tool.Version} {
		if s != redact.Printable(s) {
			return errors.New("a descriptive member contains control characters or line breaks")
		}
	}
	artifacts := map[string]string{}
	for _, a := range m.Artifacts {
		artifacts[a.Name] = a.Digest["sha256"]
	}
	postImages := map[string]bool{}
	for i, c := range m.Candidate.Changes {
		if i > 0 && m.Candidate.Changes[i-1].Path >= c.Path {
			return errors.New("the change list is not sorted by path or names a path twice")
		}
		if err := m.Policy.PathAllowed(c.Path); err != nil {
			return fmt.Errorf("change out of scope: %w", err)
		}
		switch c.Status {
		case "added", "modified":
			postImages["files/"+c.Path] = true
			if !digestRE.MatchString(c.SHA256) {
				return fmt.Errorf("digest of %s is malformed", c.Path)
			}
			if got, ok := artifacts["files/"+c.Path]; !ok || got != hexOf(c.SHA256) {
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
	for name := range artifacts {
		if strings.HasPrefix(name, "files/") && !postImages[name] {
			return fmt.Errorf("%s is not the post-image of any change", name)
		}
	}
	if m.Adapter.Kind == adapter.KindFixture && m.EvidenceClass != ClassFixture {
		return errors.New("a deterministic fixture adapter cannot produce live evidence")
	}
	if m.EvidenceClass != ClassFixture && m.EvidenceClass != ClassLive {
		return fmt.Errorf("unknown evidence class %q", m.EvidenceClass)
	}
	if iso := m.Environment.Isolation; iso != IsolationProcess && iso != IsolationContainer {
		return fmt.Errorf("unknown isolation %q", iso)
	}
	if m.Environment.Isolation == IsolationContainer && m.Policy.Image == "" {
		return errors.New("container isolation is claimed but the policy names no image")
	}
	if m.Worker != nil {
		if _, ok := artifacts[m.Worker.Log]; !ok {
			return errors.New("the worker log is not in the bundle")
		}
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
		if !digestRE.MatchString(c.Tree) {
			return fmt.Errorf("check %s names a malformed tree", key)
		}
		if strings.HasPrefix(c.Log, "files/") {
			return fmt.Errorf("log of check %s points at a post-image", key)
		}
		if _, ok := artifacts[c.Log]; !ok {
			return fmt.Errorf("log of check %s is not in the bundle", key)
		}
	}

	switch m.Verdict {
	case VerdictVerified:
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
		if m.Verdict != VerdictVerified {
			return errors.New("regression proof claimed for a candidate that was not verified")
		}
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
