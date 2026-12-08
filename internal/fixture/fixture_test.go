package fixture

import (
	"testing"

	"github.com/Nonnotech/NonnoFactory/internal/workspace"
)

func TestBaseMatchesPin(t *testing.T) {
	fx, err := Get("slugify")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := fx.Materialize(dir); err != nil {
		t.Fatal(err)
	}
	got, err := workspace.Digest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got != fx.BaseTree {
		t.Fatalf("fixture drifted: %s, pinned %s (check line endings and .gitattributes)", got, fx.BaseTree)
	}
	if fx.Policy.Digest != fx.Policy.ComputeDigest() {
		t.Fatal("fixture policy is not sealed")
	}
}
