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
