// Package policy holds the trusted inputs of a run: which commands verify a
// change and which paths a worker may touch. Policy never comes from the
// repository under work, the task text or a model.
package policy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// Check is one trusted verification command.
type Check struct {
	ID             string   `json:"id"`
	Argv           []string `json:"argv"`
	TimeoutSeconds int      `json:"timeout_seconds"`
}

// Policy is the trusted profile of a run. Field order is part of the digest.
type Policy struct {
	Digest         string   `json:"digest"`
	AllowedPaths   []string `json:"allowed_paths"`
	ProtectedPaths []string `json:"protected_paths"`
	Checks         []Check  `json:"checks"`
}

// ComputeDigest returns the policy digest: SHA-256 of the JSON encoding with
// the digest member empty.
func (p Policy) ComputeDigest() string {
	p.Digest = ""
	b, err := json.Marshal(p)
	if err != nil {
		panic(err) // only strings and ints: cannot fail
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Sealed returns a copy of p with its digest filled in.
func (p Policy) Sealed() Policy {
	p.Digest = p.ComputeDigest()
	return p
}

// ValidRelPath rejects paths that could escape a root or that differ between
// platforms.
func ValidRelPath(p string) error {
	if p == "" {
		return fmt.Errorf("empty path")
	}
	if strings.ContainsAny(p, "\\:") || strings.HasPrefix(p, "/") {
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

// Check returns the check with the given id.
func (p Policy) Check(id string) (Check, bool) {
	for _, c := range p.Checks {
		if c.ID == id {
			return c, true
		}
	}
	return Check{}, false
}
