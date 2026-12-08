package policy

import (
	"strings"
	"testing"
)

const minimal = `{"allowed_paths":["**"],"checks":[{"id":"t","argv":["go","test"],"timeout_seconds":5}]`

// Audit A-14: one document, one reading.
func TestParseIsStrict(t *testing.T) {
	if _, err := Parse([]byte(minimal + "}")); err != nil {
		t.Fatalf("the minimal policy must parse: %v", err)
	}
	for name, doc := range map[string]string{
		"trailing brace":   minimal + "}}",
		"trailing value":   minimal + "} {}",
		"trailing bracket": minimal + "}]",
		"duplicate member": `{"allowed_paths":["a"],` + minimal[1:] + "}",
		"nested duplicate": `{"allowed_paths":["**"],"checks":[{"id":"t","id":"u","argv":["go"],"timeout_seconds":5}]}`,
		"unknown member":   minimal + `,"surprise":1}`,
	} {
		if _, err := Parse([]byte(doc)); err == nil {
			t.Errorf("%s: accepted %s", name, doc)
		}
	}
}

// Audit A-16: an image is a plain reference pinned by a full digest, never
// something a container CLI could read as an option.
func TestImageMustBeAPlainPinnedReference(t *testing.T) {
	digest := strings.Repeat("a", 64)
	good := []string{"golang@sha256:" + digest, "golang:1.24-alpine@sha256:" + digest, "ghcr.io/org/img:tag@sha256:" + digest}
	bad := []string{
		"golang:latest", "x@sha256:", "x@sha256:abc", "--privileged@sha256:" + digest,
		"-v/:/host@sha256:" + digest, "img @sha256:" + digest, "img@sha256:" + strings.Repeat("A", 64),
		"img@sha256:" + digest + " --privileged",
	}
	for _, image := range good {
		if _, err := Parse([]byte(minimal + `,"image":"` + image + `"}`)); err != nil {
			t.Errorf("%s: %v", image, err)
		}
	}
	for _, image := range bad {
		if _, err := Parse([]byte(minimal + `,"image":"` + image + `"}`)); err == nil {
			t.Errorf("accepted image %q", image)
		}
	}
}
