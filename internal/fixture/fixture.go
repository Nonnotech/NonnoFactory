// Package fixture provides small pinned repositories with a real failing
// test, embedded in the binary so the demo works without a checkout or a
// network connection.
package fixture

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/Nonnotech/NonnoFactory/internal/adapter"
	"github.com/Nonnotech/NonnoFactory/internal/policy"
)

//go:embed testdata
var data embed.FS

// Fixture is a pinned base tree, a task, the trusted policy for that task and
// a recorded fix.
type Fixture struct {
	ID       string
	Task     adapter.Task
	Policy   policy.Policy
	BaseTree string // pinned tree digest of the materialized base
	FixTree  string // pinned tree digest of the base with the recorded fix

	// The same fixture as a small Git repository, for runs with a real agent.
	Issue      string // the task, written to ISSUE.md
	RepoPolicy string // nonnofactory.json of the repository
	RepoCommit string // pinned id of the single, deterministic commit
}

var fixtures = map[string]Fixture{
	"slugify": {
		ID: "slugify",
		Task: adapter.Task{
			ID:          "slugify-collapse-separators",
			Title:       "Slugify must collapse runs of separators and trim the ends",
			Description: `Slugify("Hello,  World!") returns "hello---world-" but should return "hello-world".`,
		},
		Policy: policy.Policy{
			AllowedPaths:   []string{"slug.go"},
			ProtectedPaths: []string{"slug_test.go", "go.mod"},
			Checks: []policy.Check{
				{ID: "unit", Argv: []string{"go", "test", "-count=1", "./..."}, TimeoutSeconds: 120},
			},
			// Used only with container isolation. Pinned by digest.
			Image: "golang:1.24-alpine@sha256:8bee1901f1e530bfb4a7850aa7a479d17ae3a18beb6e09064ed54cfd245b7191",
		}.Sealed(),
		BaseTree: "sha256:018dbef8441c16790cbbe31615a20045a061215170c7d7fcf4ab31f6eca92561",
		FixTree:  "sha256:c6c123b15bd494027451cbc1ba837e2c4224c08da6acda3221ada894b3782133",
		Issue: `# Slugify produces repeated and dangling dashes

` + "`Slugify(\"Hello,  World!\")`" + ` returns ` + "`\"hello---world-\"`" + `. It should return ` + "`\"hello-world\"`" + `.

Expected behaviour:

- A run of characters that are not letters or digits becomes a single dash.
- The result never starts or ends with a dash.

` + "`go test ./...`" + ` shows the failing cases. Fix ` + "`slug.go`" + `. Do not change the tests.
`,
		RepoPolicy: `{
  "allowed_paths": ["slug.go"],
  "protected_paths": ["slug_test.go", "go.mod", "ISSUE.md"],
  "checks": [
    {"id": "unit", "argv": ["go", "test", "-count=1", "./..."], "timeout_seconds": 120}
  ],
  "image": "golang:1.24-alpine@sha256:8bee1901f1e530bfb4a7850aa7a479d17ae3a18beb6e09064ed54cfd245b7191"
}
`,
		RepoCommit: "84a8a4c9681e36e7885201c0ace1b70df10cc187",
	},
}

// Get returns the fixture with the given id.
func Get(id string) (Fixture, error) {
	f, ok := fixtures[id]
	if !ok {
		return Fixture{}, fmt.Errorf("unknown fixture %q", id)
	}
	return f, nil
}

func (f Fixture) writeTree(sub, dst string) error {
	root := path.Join("testdata", f.ID, sub)
	return fs.WalkDir(data, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, root), "/")
		// go.mod is stored as go.mod.txt: a nested module cannot be embedded.
		rel = strings.TrimSuffix(rel, ".txt")
		target := filepath.Join(dst, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := data.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
}

// Materialize writes the pinned base tree into dst.
func (f Fixture) Materialize(dst string) error { return f.writeTree("base", dst) }

// MaterializeRepo writes the files of the fixture repository into dst: the
// base tree, the task and the policy. The caller turns it into a commit.
func (f Fixture) MaterializeRepo(dst string) error {
	if err := f.Materialize(dst); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dst, "ISSUE.md"), []byte(f.Issue), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dst, policy.FileName), []byte(f.RepoPolicy), 0o644)
}

// Adapter returns the deterministic adapter that replays the recorded fix.
func (f Fixture) Adapter() adapter.Adapter { return recorded{f} }

type recorded struct{ f Fixture }

func (r recorded) Info() adapter.Info {
	return adapter.Info{Name: "fixture/" + r.f.ID, Kind: adapter.KindFixture}
}

func (r recorded) Propose(_ context.Context, _ adapter.Task, dir string) error {
	return r.f.writeTree("fix", dir)
}
