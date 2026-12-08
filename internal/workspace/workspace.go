// Package workspace copies directory trees and computes the canonical tree
// digest defined in docs/spec/evidence-v0.md.
package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

// HashBytes returns the digest of b in "sha256:<hex>" form.
func HashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Files returns the digest of every regular file under root, keyed by its
// slash-separated relative path. A top-level .git directory is skipped.
// Symbolic links and other irregular files are an error.
func Files(root string) (map[string]string, error) {
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("workspace: %s is not a regular file", rel)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out[rel] = HashBytes(b)
		return nil
	})
	return out, err
}

// Digest returns the canonical tree digest of root.
func Digest(root string) (string, error) {
	files, err := Files(root)
	if err != nil {
		return "", err
	}
	return DigestOf(files), nil
}

// DigestOf computes the tree digest from a path-to-digest map as returned by
// Files.
func DigestOf(files map[string]string) string {
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	h := sha256.New()
	for _, p := range paths {
		io.WriteString(h, p)
		h.Write([]byte{0})
		io.WriteString(h, files[p][len("sha256:"):])
		h.Write([]byte{'\n'})
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// Copy copies the regular files under src into dst. A top-level .git
// directory is skipped.
//
// dst must not exist, and nothing in it may exist by the time it is written:
// a directory or file that somebody else put there first is an error, not
// something to merge with. The parent of dst must exist.
func Copy(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			if filepath.ToSlash(rel) == ".git" {
				return filepath.SkipDir
			}
			return os.Mkdir(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("workspace: %s is not a regular file", filepath.ToSlash(rel))
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		// Keep the executable bit: checks may run scripts from the tree.
		mode := os.FileMode(0o644)
		if info, err := d.Info(); err == nil && info.Mode()&0o111 != 0 {
			mode = 0o755
		}
		f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		if _, err := f.Write(b); err != nil {
			f.Close()
			return err
		}
		return f.Close()
	})
}
