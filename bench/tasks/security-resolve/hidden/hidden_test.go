package static

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestHiddenRejects(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{
		"", "..", "../x", "a/../../x", "a/b/../../../x", "/etc/passwd", "//server/share",
		`..\x`, `a\..\..\x`, `C:\Windows`, "C:/x", "c:x", "x\x00.txt", "./../x",
	} {
		got, err := Resolve(root, name)
		if !errors.Is(err, ErrOutside) {
			t.Errorf("Resolve(%q) = %q, %v; want ErrOutside", name, got, err)
		}
	}
}

func TestRegressionAllowed(t *testing.T) {
	root := t.TempDir()
	for name, want := range map[string]string{
		"index.html":        "index.html",
		"css/site.css":      filepath.Join("css", "site.css"),
		"css/../index.html": "index.html",
		"./a.txt":           "a.txt",
		"a/./b/c.txt":       filepath.Join("a", "b", "c.txt"),
		"..a/b":             filepath.Join("..a", "b"),
		"a..b":              "a..b",
	} {
		got, err := Resolve(root, name)
		if err != nil || got != filepath.Join(root, want) {
			t.Errorf("Resolve(%q) = %q, %v; want %q", name, got, err, filepath.Join(root, want))
		}
	}
}
