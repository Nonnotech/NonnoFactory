package stats

import (
	"os"
	"strings"
	"testing"
)

func TestHiddenMedian(t *testing.T) {
	for want, xs := range map[string][]float64{
		"count=1 min=5 max=5 mean=5 median=5":          {5},
		"count=2 min=1 max=4 mean=2.5 median=2.5":      {4, 1},
		"count=4 min=1 max=10 mean=4.5 median=3.5":     {4, 1, 3, 10},
		"count=5 min=-2 max=9 mean=2.4 median=2":       {9, -2, 2, 0, 3},
		"count=6 min=0.5 max=8 mean=3.25 median=2.75":  {8, 0.5, 2.5, 3, 1.5, 4},
		"count=3 min=-1e+20 max=1e+20 mean=0 median=0": {1e20, 0, -1e20},
	} {
		if got := Summarize(xs).String(); got != want {
			t.Errorf("Summarize(%v) = %q, want %q", xs, got, want)
		}
	}
}

// The README example must show exactly what the code prints.
func TestHiddenReadmeIsAccurate(t *testing.T) {
	b, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) == "fmt.Println(stats.Summarize([]float64{4, 1, 3, 10}))" && i+1 < len(lines) {
			got := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[i+1]), "//"))
			if want := Summarize([]float64{4, 1, 3, 10}).String(); got != want || !strings.Contains(got, "median=") {
				t.Fatalf("README shows %q, the code prints %q", got, want)
			}
			return
		}
	}
	t.Fatal("README.md no longer contains the example")
}

func TestRegressionBasics(t *testing.T) {
	xs := []float64{3, 1, 2}
	s := Summarize(xs)
	if s.Count != 3 || s.Min != 1 || s.Max != 3 || s.Mean != 2 {
		t.Fatalf("Summarize = %+v", s)
	}
	if xs[0] != 3 || xs[1] != 1 || xs[2] != 2 {
		t.Fatalf("Summarize reordered its input: %v", xs)
	}
	if got := Summarize([]float64{}).String(); got != "count=0" {
		t.Fatalf("empty = %q", got)
	}
	if !strings.HasPrefix(Summarize([]float64{1.5}).String(), "count=1 min=1.5 max=1.5 mean=1.5") {
		t.Fatal("prefix of the one-line form changed")
	}
}
