// Package policy holds the trusted inputs of a run: which commands verify a
// change and which paths a worker may touch. Policy never comes from the
// candidate under review, the task text or a model.
package policy

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// FileName is the conventional name of a policy file at a repository root.
const FileName = "nonnofactory.json"

// Check is one trusted verification command.
type Check struct {
	ID             string   `json:"id"`
	Argv           []string `json:"argv"`
	TimeoutSeconds int      `json:"timeout_seconds"`
}

// Policy is the trusted profile of a run. Field order, omission of empty
// optional members and sorted map keys are part of the digest.
type Policy struct {
	Digest         string   `json:"digest"`
	AllowedPaths   []string `json:"allowed_paths"`
	ProtectedPaths []string `json:"protected_paths"`
	Checks         []Check  `json:"checks"`
	// Env sets variables for checks, on top of the built-in defaults.
	Env map[string]string `json:"env,omitempty"`
	// Image is the container image for container isolation. It must be
	// pinned by digest.
	Image string `json:"image,omitempty"`
	// Network allows network access from a container. Off by default.
	Network bool `json:"network,omitempty"`
}

// ComputeDigest returns the policy digest: SHA-256 of the JSON encoding with
// the digest member empty.
func (p Policy) ComputeDigest() string {
	p.Digest = ""
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(p); err != nil {
		panic(err) // strings, ints and bools only: cannot fail
	}
	sum := sha256.Sum256(bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Sealed returns a copy of p with its digest filled in.
func (p Policy) Sealed() Policy {
	p.Digest = p.ComputeDigest()
	return p
}

var (
	idRE  = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	envRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// Validate reports whether p is well formed.
func (p Policy) Validate() error {
	if len(p.Checks) == 0 {
		return errors.New("policy has no checks")
	}
	seen := map[string]bool{}
	for _, c := range p.Checks {
		if !idRE.MatchString(c.ID) {
			return fmt.Errorf("check id %q must match %s", c.ID, idRE)
		}
		if seen[c.ID] {
			return fmt.Errorf("check id %q is used twice", c.ID)
		}
		seen[c.ID] = true
		if len(c.Argv) == 0 || c.Argv[0] == "" {
			return fmt.Errorf("check %s has no command", c.ID)
		}
		if c.TimeoutSeconds < 1 || c.TimeoutSeconds > 86400 {
			return fmt.Errorf("check %s: timeout_seconds must be between 1 and 86400", c.ID)
		}
	}
	if len(p.AllowedPaths) == 0 {
		return errors.New("policy allows no paths")
	}
	for _, pat := range append(append([]string{}, p.AllowedPaths...), p.ProtectedPaths...) {
		if pat == "**" {
			continue
		}
		if err := ValidRelPath(strings.TrimSuffix(pat, "/")); err != nil {
			return fmt.Errorf("pattern: %w", err)
		}
	}
	for name := range p.Env {
		if !envRE.MatchString(name) {
			return fmt.Errorf("env name %q is not valid", name)
		}
	}
	if p.Image != "" && !strings.Contains(p.Image, "@sha256:") {
		return fmt.Errorf("image %q must be pinned by digest (name@sha256:…)", p.Image)
	}
	return nil
}

// Parse reads a policy file. Unknown members are an error. A digest in the
// file is optional but must be correct when present.
func Parse(b []byte) (Policy, error) {
	var p Policy
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return Policy{}, fmt.Errorf("policy: %w", err)
	}
	if err := p.Validate(); err != nil {
		return Policy{}, err
	}
	if p.Digest != "" && p.Digest != p.ComputeDigest() {
		return Policy{}, errors.New("policy: digest member does not match the contents")
	}
	return p.Sealed(), nil
}

// Protecting returns a sealed copy of p in which path is also protected.
func (p Policy) Protecting(path string) Policy {
	for _, pat := range p.ProtectedPaths {
		if pat == path {
			return p.Sealed()
		}
	}
	p.ProtectedPaths = append(append([]string{}, p.ProtectedPaths...), path)
	return p.Sealed()
}

// ValidRelPath rejects paths that could escape a root or that differ between
// platforms.
func ValidRelPath(p string) error {
	if p == "" {
		return fmt.Errorf("empty path")
	}
	if strings.ContainsAny(p, "\\:\x00") || strings.HasPrefix(p, "/") {
		return fmt.Errorf("path %q is not a portable relative path", p)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("path %q is not a clean relative path", p)
		}
	}
	return nil
}

func match(pattern, path string, fold bool) bool {
	if pattern == "**" {
		return true
	}
	if fold {
		pattern, path = strings.ToLower(pattern), strings.ToLower(path)
	}
	if strings.HasSuffix(pattern, "/") {
		return strings.HasPrefix(path, pattern)
	}
	return pattern == path
}

// PathAllowed reports whether a worker may change path. Protected paths win
// over allowed paths and are compared case-insensitively, because some file
// systems are.
func (p Policy) PathAllowed(path string) error {
	if err := ValidRelPath(path); err != nil {
		return err
	}
	for _, pat := range p.ProtectedPaths {
		if match(pat, path, true) {
			return fmt.Errorf("path %q is protected by policy", path)
		}
	}
	for _, pat := range p.AllowedPaths {
		if match(pat, path, false) {
			return nil
		}
	}
	return fmt.Errorf("path %q is outside the allowed scope", path)
}
