package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDigestKnownVector(t *testing.T) {
	// Computed independently with sha256sum, following docs/spec/evidence-v0.md:
	// sha256("a.txt" 0x00 hex(sha256("hello\n")) 0x0A)
	root := t.TempDir()
	write(t, root, "a.txt", "hello\n")
	got, err := Digest(root)
	if err != nil {
		t.Fatal(err)
	}
	if want := "sha256:fff1f61528ddd46e6ced7d0d911d8d3c0ff08010b39fc34733666beedad47cc2"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestDigestIsContentAndPathSensitive(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	write(t, a, "dir/x.go", "one")
	write(t, b, "dir/x.go", "one")
	da, _ := Digest(a)
	db, _ := Digest(b)
	if da != db {
		t.Fatal("identical trees must have identical digests")
	}
	write(t, b, "dir/x.go", "two")
	if db2, _ := Digest(b); db2 == da {
		t.Fatal("content change must change the digest")
	}
	c := t.TempDir()
	write(t, c, "dir/y.go", "one")
	if dc, _ := Digest(c); dc == da {
		t.Fatal("path change must change the digest")
	}
}

func TestGitDirIsIgnoredAndCopySkipsIt(t *testing.T) {
	a := t.TempDir()
	write(t, a, "x", "1")
	before, _ := Digest(a)
	write(t, a, ".git/HEAD", "ref")
	after, _ := Digest(a)
	if before != after {
		t.Fatal(".git must not affect the digest")
	}
	dst := filepath.Join(t.TempDir(), "copy")
	if err := Copy(a, dst); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, ".git")); !os.IsNotExist(err) {
		t.Fatal(".git must not be copied")
	}
	if d, _ := Digest(dst); d != before {
		t.Fatal("copy must preserve the digest")
	}
}
