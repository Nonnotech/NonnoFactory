package policy

import (
	"encoding/json"
	"testing"
)

var p = Policy{
	AllowedPaths:   []string{"slug.go", "pkg/"},
	ProtectedPaths: []string{"slug_test.go", "go.mod", "pkg/testdata/"},
	Checks:         []Check{{ID: "unit", Argv: []string{"go", "test"}, TimeoutSeconds: 5}},
}.Sealed()

func TestPathAllowed(t *testing.T) {
	cases := map[string]bool{
		"slug.go":             true,
		"pkg/a/b.go":          true,
		"other.go":            false,
		"slug_test.go":        false,
		"SLUG_TEST.GO":        false, // case-insensitive file systems
		"Go.Mod":              false,
		"pkg/testdata/x":      false,
		"../slug.go":          false,
		"/abs/slug.go":        false,
		"pkg/../slug_test.go": false,
		`pkg\a.go`:            false,
		"":                    false,
	}
	for path, want := range cases {
		if got := p.PathAllowed(path) == nil; got != want {
			t.Errorf("PathAllowed(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestDigestSurvivesJSONRoundTripAndDetectsChange(t *testing.T) {
	b, _ := json.Marshal(p)
	var q Policy
	if err := json.Unmarshal(b, &q); err != nil {
		t.Fatal(err)
	}
	if q.ComputeDigest() != p.Digest {
		t.Fatal("digest must survive a JSON round trip")
	}
	q.Checks[0].Argv = []string{"true"}
	if q.ComputeDigest() == p.Digest {
		t.Fatal("changing a command must change the digest")
	}
}

func TestParse(t *testing.T) {
	good := `{"allowed_paths":["**"],"protected_paths":["tests/"],"checks":[{"id":"unit","argv":["go","test"],"timeout_seconds":60}]}`
	p, err := Parse([]byte(good))
	if err != nil {
		t.Fatal(err)
	}
	if p.Digest == "" || p.PathAllowed("any/where.go") != nil || p.PathAllowed("tests/x_test.go") == nil {
		t.Errorf("parsed policy behaves wrongly: %+v", p)
	}
	if q := p.Protecting("nonnofactory.json"); q.PathAllowed("nonnofactory.json") == nil || q.Digest == p.Digest {
		t.Error("Protecting must protect the path and change the digest")
	}
	bad := map[string]string{
		"unknown member":   `{"allowed_paths":["**"],"checks":[{"id":"u","argv":["x"],"timeout_seconds":1}],"hooks":[]}`,
		"no checks":        `{"allowed_paths":["**"],"checks":[]}`,
		"no allowed paths": `{"checks":[{"id":"u","argv":["x"],"timeout_seconds":1}]}`,
		"id with a slash":  `{"allowed_paths":["**"],"checks":[{"id":"../u","argv":["x"],"timeout_seconds":1}]}`,
		"duplicate id":     `{"allowed_paths":["**"],"checks":[{"id":"u","argv":["x"],"timeout_seconds":1},{"id":"u","argv":["y"],"timeout_seconds":1}]}`,
		"empty argv":       `{"allowed_paths":["**"],"checks":[{"id":"u","argv":[],"timeout_seconds":1}]}`,
		"no timeout":       `{"allowed_paths":["**"],"checks":[{"id":"u","argv":["x"]}]}`,
		"escaping pattern": `{"allowed_paths":["../x"],"checks":[{"id":"u","argv":["x"],"timeout_seconds":1}]}`,
		"unpinned image":   `{"allowed_paths":["**"],"image":"golang:latest","checks":[{"id":"u","argv":["x"],"timeout_seconds":1}]}`,
		"wrong digest":     `{"digest":"sha256:00","allowed_paths":["**"],"checks":[{"id":"u","argv":["x"],"timeout_seconds":1}]}`,
	}
	for name, doc := range bad {
		if _, err := Parse([]byte(doc)); err == nil {
			t.Errorf("%s: policy was accepted", name)
		}
	}
}
