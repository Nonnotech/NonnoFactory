package stats

import "testing"

func TestEmpty(t *testing.T) {
	if got := Summarize(nil).String(); got != "count=0" {
		t.Fatalf("got %q", got)
	}
}

func TestMedianInString(t *testing.T) {
	if got := Summarize([]float64{3, 1, 2}).String(); got != "count=3 min=1 max=3 mean=2 median=2" {
		t.Fatalf("got %q", got)
	}
}
