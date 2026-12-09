package static

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestResolve(t *testing.T) {
	root := t.TempDir()
	got, err := Resolve(root, "css/site.css")
	if err != nil || got != filepath.Join(root, "css", "site.css") {
		t.Fatalf("Resolve = %q, %v", got, err)
	}
}

func TestRejectsParent(t *testing.T) {
	if _, err := Resolve(t.TempDir(), "../secret.txt"); !errors.Is(err, ErrOutside) {
		t.Fatalf("Resolve(../secret.txt) error = %v, want ErrOutside", err)
	}
}
