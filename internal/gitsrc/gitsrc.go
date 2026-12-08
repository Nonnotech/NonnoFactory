// Package gitsrc reads exact commits out of a local Git repository.
//
// A snapshot of a commit is its tree as stored in the object database: no
// line-ending conversion, no filters and no attributes from the repository
// apply, so the same commit yields the same tree on every platform.
package gitsrc

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/Nonnotech/NonnoFactory/internal/policy"
)

var shaRE = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// ValidSHA reports whether s is a full SHA-1 or SHA-256 object name.
func ValidSHA(s string) bool { return shaRE.MatchString(s) }

func git(ctx context.Context, repo string, args ...string) *exec.Cmd {
	full := append([]string{"-C", repo, "-c", "core.autocrlf=false", "-c", "core.eol=lf"}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C", "GIT_NO_REPLACE_OBJECTS=1")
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
	return run(git(ctx, repo, "cat-file", "blob", sha+":"+path))
}

// Export writes the tree of commit sha into dst, which must not exist.
//
// The tree is read entry by entry from the object database. `git archive`
// is deliberately not used: it obeys .gitattributes found in the commit
// (export-ignore, export-subst, ident, eol, filters), so a commit could hide
// files from the snapshot or change their content.
//
// Symbolic links and submodules are not supported and cause an error.
func Export(ctx context.Context, repo, sha, dst string) error {
	if !ValidSHA(sha) {
		return fmt.Errorf("invalid commit id %q", sha)
	}
	if err := os.Mkdir(dst, 0o755); err != nil {
		return err
	}
	listing, err := run(git(ctx, repo, "ls-tree", "-r", "-z", "--full-tree", sha))
	if err != nil {
		return err
	}
	type entry struct {
		path, blob string
		mode       os.FileMode
	}
	var entries []entry
	var ids bytes.Buffer
	for _, rec := range bytes.Split(listing, []byte{0}) {
		if len(rec) == 0 {
			continue
		}
		meta, path, ok := strings.Cut(string(rec), "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 {
			return fmt.Errorf("unexpected tree entry %q", rec)
		}
		if err := policy.ValidRelPath(path); err != nil {
			return fmt.Errorf("commit contains an unsupported path: %w", err)
		}
		var mode os.FileMode
		switch {
		case f[0] == "100644" && f[1] == "blob":
			mode = 0o644
		case f[0] == "100755" && f[1] == "blob":
			mode = 0o755
		default:
			return fmt.Errorf("commit contains %s (mode %s), which is not a regular file; symbolic links and submodules are not supported yet", path, f[0])
		}
		if !ValidSHA(f[2]) {
			return fmt.Errorf("unexpected object name %q", f[2])
		}
		entries = append(entries, entry{path, f[2], mode})
		ids.WriteString(f[2] + "\n")
	}
	if len(entries) == 0 {
		return nil
	}
	cmd := git(ctx, repo, "cat-file", "--batch")
	cmd.Stdin = &ids
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("git: %w", err)
	}
	writeErr := writeBlobs(bufio.NewReader(stdout), dst, len(entries), func(i int) (string, string, os.FileMode) {
		return entries[i].path, entries[i].blob, entries[i].mode
	})
	io.Copy(io.Discard, stdout)
	if err := cmd.Wait(); err != nil && writeErr == nil {
		return fmt.Errorf("git cat-file: %s", strings.TrimSpace(firstNonEmpty(stderr.String(), err.Error())))
	}
	return writeErr
}

// writeBlobs reads n records of `git cat-file --batch` output and writes each
// as the file named by entry(i).
func writeBlobs(r *bufio.Reader, dst string, n int, entry func(int) (path, blob string, mode os.FileMode)) error {
	for i := 0; i < n; i++ {
		path, blob, mode := entry(i)
		header, err := r.ReadString('\n')
		if err != nil {
			return fmt.Errorf("git cat-file: %w", err)
		}
		f := strings.Fields(header)
		if len(f) != 3 || f[0] != blob || f[1] != "blob" {
			return fmt.Errorf("git cat-file: unexpected answer %q for %s", strings.TrimSpace(header), path)
		}
		size, err := strconv.ParseInt(f[2], 10, 64)
		if err != nil || size < 0 {
			return fmt.Errorf("git cat-file: unexpected size %q", f[2])
		}
		target := filepath.Join(dst, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		if _, err := io.CopyN(out, r, size); err != nil {
			out.Close()
			return err
		}
		if err := out.Close(); err != nil {
			return err
		}
		if b, err := r.ReadByte(); err != nil || b != '\n' {
			return errors.New("git cat-file: malformed record")
		}
	}
	return nil
}

// ChangedPaths lists the paths that differ between two commits, without
// rename detection: a moved file appears under both names.
func ChangedPaths(ctx context.Context, repo, from, to string) ([]string, error) {
	if !ValidSHA(from) || !ValidSHA(to) {
		return nil, fmt.Errorf("invalid commit id")
	}
	out, err := run(git(ctx, repo, "diff-tree", "-r", "-z", "--no-renames", "--name-only", from, to))
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, p := range bytes.Split(out, []byte{0}) {
		if len(p) > 0 {
			paths = append(paths, string(p))
		}
	}
	return paths, nil
}

// FileChange is one path to write or remove when building a commit.
type FileChange struct {
	Path    string
	Deleted bool
	Content []byte
}

var modeRE = regexp.MustCompile(`^(100644|100755) `)

// CommitChanges creates a commit whose parent is base and whose tree is the
// tree of base with the given changes applied. It works on a private index,
// so the working tree, the index and HEAD of the repository are untouched.
// Nothing refers to the new commit until the caller creates a branch.
func CommitChanges(ctx context.Context, repo, base string, changes []FileChange, message string) (string, error) {
	if !ValidSHA(base) {
		return "", fmt.Errorf("invalid commit id %q", base)
	}
	index, err := os.CreateTemp("", "nonnofactory-index-")
	if err != nil {
		return "", err
	}
	index.Close()
	os.Remove(index.Name()) // git wants to create it
	defer os.Remove(index.Name())
	abs, err := filepath.Abs(index.Name())
	if err != nil {
		return "", err
	}
	g := func(stdin []byte, args ...string) (string, error) {
		cmd := git(ctx, repo, args...)
		cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+abs)
		if stdin != nil {
			cmd.Stdin = bytes.NewReader(stdin)
		}
		out, err := run(cmd)
		return strings.TrimSpace(string(out)), err
	}
	if _, err := g(nil, "read-tree", base); err != nil {
		return "", err
	}
	for _, c := range changes {
		if err := policy.ValidRelPath(c.Path); err != nil {
			return "", err
		}
		if c.Deleted {
			if _, err := g(nil, "update-index", "--force-remove", "--", c.Path); err != nil {
				return "", err
			}
			continue
		}
		// Keep the mode of an existing file, in particular its executable bit.
		mode := "100644"
		if entry, _ := g(nil, "ls-files", "--stage", "--", c.Path); modeRE.MatchString(entry) {
			mode = entry[:6]
		}
		blob, err := g(c.Content, "hash-object", "-w", "--stdin")
		if err != nil {
			return "", err
		}
		if _, err := g(nil, "update-index", "--add", "--cacheinfo", mode+","+blob+","+c.Path); err != nil {
			return "", err
		}
	}
	tree, err := g(nil, "write-tree")
	if err != nil {
		return "", err
	}
	commit, err := g([]byte(message), "commit-tree", tree, "-p", base)
	if err != nil {
		return "", fmt.Errorf("%w (is user.name and user.email configured?)", err)
	}
	if !ValidSHA(commit) {
		return "", fmt.Errorf("unexpected object name %q", commit)
	}
	return commit, nil
}

// CreateBranch makes a new branch point at commit. It fails if the branch
// exists.
func CreateBranch(ctx context.Context, repo, name, commit string) error {
	if !ValidSHA(commit) {
		return fmt.Errorf("invalid commit id %q", commit)
	}
	if name == "" || strings.HasPrefix(name, "-") {
		return fmt.Errorf("invalid branch name %q", name)
	}
	if _, err := run(git(ctx, repo, "check-ref-format", "--branch", name)); err != nil {
		return fmt.Errorf("invalid branch name %q", name)
	}
	if _, err := run(git(ctx, repo, "branch", "--", name, commit)); err != nil {
		return err
	}
	return nil
}

// InitDeterministic turns the files in dir into a new repository with one
// commit whose id depends only on the file contents and the message: fixed
// author, fixed date, no hooks, no signing, no line-ending conversion. Two
// people who run it on the same files get the same commit id.
func InitDeterministic(ctx context.Context, dir, message string) (string, error) {
	const who, when = "NonnoFactory Demo", "2026-01-01T00:00:00+00:00"
	steps := [][]string{
		{"init", "--quiet", "--initial-branch=main", "--object-format=sha1", "--template="},
		{"-c", "core.excludesFile=", "-c", "core.fileMode=false", "add", "--all"},
		{"-c", "commit.gpgsign=false", "-c", "core.hooksPath=", "commit", "--quiet", "--no-verify", "-m", message},
	}
	for _, args := range steps {
		cmd := git(ctx, dir, args...)
		cmd.Env = append(cmd.Env,
			"GIT_AUTHOR_NAME="+who, "GIT_AUTHOR_EMAIL=demo@nonnofactory.invalid", "GIT_AUTHOR_DATE="+when,
			"GIT_COMMITTER_NAME="+who, "GIT_COMMITTER_EMAIL=demo@nonnofactory.invalid", "GIT_COMMITTER_DATE="+when,
			"GIT_CONFIG_NOSYSTEM=1")
		if _, err := run(cmd); err != nil {
			return "", err
		}
	}
	return Resolve(ctx, dir, "HEAD")
}
