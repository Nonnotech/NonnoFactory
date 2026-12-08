// Package gitsrc reads exact commits out of a local Git repository.
//
// A snapshot of a commit is the output of `git archive` for that commit with
// automatic line-ending conversion disabled, so the same commit yields the
// same tree on every platform.
package gitsrc

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Nonnotech/NonnoFactory/internal/policy"
)

var shaRE = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// ValidSHA reports whether s is a full SHA-1 or SHA-256 object name.
func ValidSHA(s string) bool { return shaRE.MatchString(s) }

func git(ctx context.Context, repo string, args ...string) *exec.Cmd {
	full := append([]string{"-C", repo, "-c", "core.autocrlf=false", "-c", "core.eol=lf"}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	return cmd
}

func run(cmd *exec.Cmd) ([]byte, error) {
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git: %s", strings.TrimSpace(firstNonEmpty(stderr.String(), err.Error())))
	}
	return out, nil
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// Resolve turns a revision such as "main" or "HEAD~1" into a full commit id.
func Resolve(ctx context.Context, repo, rev string) (string, error) {
	if rev == "" || strings.HasPrefix(rev, "-") {
		return "", fmt.Errorf("invalid revision %q", rev)
	}
	out, err := run(git(ctx, repo, "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}"))
	if err != nil {
		return "", fmt.Errorf("cannot resolve revision %q in %s", rev, repo)
	}
	sha := strings.TrimSpace(string(out))
	if !ValidSHA(sha) {
		return "", fmt.Errorf("unexpected object name %q", sha)
	}
	return sha, nil
}

// Subject returns the first line of a commit message.
func Subject(ctx context.Context, repo, sha string) (string, error) {
	if !ValidSHA(sha) {
		return "", fmt.Errorf("invalid commit id %q", sha)
	}
	out, err := run(git(ctx, repo, "log", "-1", "--format=%s", sha))
	return strings.TrimSpace(string(out)), err
}

// ReadFile returns the content of path as of commit sha.
func ReadFile(ctx context.Context, repo, sha, path string) ([]byte, error) {
	if !ValidSHA(sha) {
		return nil, fmt.Errorf("invalid commit id %q", sha)
	}
	if err := policy.ValidRelPath(path); err != nil {
		return nil, err
	}
	return run(git(ctx, repo, "show", sha+":"+path))
}

// Export writes the tree of commit sha into dst, which is created.
// Symbolic links and submodules are not supported and cause an error.
func Export(ctx context.Context, repo, sha, dst string) error {
	if !ValidSHA(sha) {
		return fmt.Errorf("invalid commit id %q", sha)
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	cmd := git(ctx, repo, "archive", "--format=tar", sha)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("git: %w", err)
	}
	untarErr := untar(stdout, dst)
	io.Copy(io.Discard, stdout)
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("git archive: %s", strings.TrimSpace(firstNonEmpty(stderr.String(), err.Error())))
	}
	return untarErr
}

func untar(r io.Reader, dst string) error {
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		name := strings.TrimSuffix(h.Name, "/")
		if name == "" {
			continue
		}
		if err := policy.ValidRelPath(name); err != nil {
			return fmt.Errorf("commit contains an unsupported path: %w", err)
		}
		target := filepath.Join(dst, filepath.FromSlash(name))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(0o644)
			if h.Mode&0o111 != 0 {
				mode = 0o755
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
			if err != nil {
				return err
			}
			if _, err := io.Copy(f, tr); err != nil {
				f.Close()
				return err
			}
			if err := f.Close(); err != nil {
				return err
			}
		default:
			return fmt.Errorf("commit contains %s, which is not a regular file; symbolic links and submodules are not supported yet", name)
		}
	}
}
