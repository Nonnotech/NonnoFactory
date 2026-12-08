package evidence

import "testing"

func TestUnifiedDiff(t *testing.T) {
	got := UnifiedDiff("f.txt", "a\nb\nc\n", "a\nB\nc\nd\n")
	want := "--- a/f.txt\n+++ b/f.txt\n@@ -1,3 +1,4 @@\n a\n-b\n+B\n c\n+d\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if got := UnifiedDiff("n.txt", "", "x\n"); got != "--- a/n.txt\n+++ b/n.txt\n@@ -1,0 +1,1 @@\n+x\n" {
		t.Fatalf("added file diff:\n%s", got)
	}
}
