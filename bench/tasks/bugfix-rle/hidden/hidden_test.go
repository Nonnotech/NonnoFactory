package rle

import (
	"strings"
	"testing"
)

func TestHiddenLongRuns(t *testing.T) {
	for n, want := range map[int]string{9: "9x", 10: "9x1x", 18: "9x9x", 19: "9x9x1x", 30: "9x9x9x3x"} {
		if got := Encode(strings.Repeat("x", n)); got != want {
			t.Errorf("Encode(%d x) = %q, want %q", n, got, want)
		}
	}
}

func TestHiddenRoundTrip(t *testing.T) {
	for _, s := range []string{
		"", "a", "1112", "0000000000000", "ab" + strings.Repeat("7", 25) + "c",
		strings.Repeat("é", 11), "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz",
	} {
		got, err := Decode(Encode(s))
		if err != nil || got != s {
			t.Errorf("round trip of %q = %q, %v", s, got, err)
		}
	}
}

func TestRegressionShortRuns(t *testing.T) {
	cases := map[string]string{"": "", "a": "1a", "aaabcc": "3a1b2c", "1112": "3112", "abab": "1a1b1a1b"}
	for in, want := range cases {
		if got := Encode(in); got != want {
			t.Errorf("Encode(%q) = %q, want %q", in, got, want)
		}
		if got, err := Decode(want); err != nil || got != in {
			t.Errorf("Decode(%q) = %q, %v", want, got, err)
		}
	}
	for _, bad := range []string{"3", "0a", "xa"} {
		if _, err := Decode(bad); err == nil {
			t.Errorf("Decode(%q) succeeded", bad)
		}
	}
}
