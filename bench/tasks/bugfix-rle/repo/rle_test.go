package rle

import "testing"

func TestEncode(t *testing.T) {
	if got := Encode("aaabcc"); got != "3a1b2c" {
		t.Fatalf("Encode = %q, want 3a1b2c", got)
	}
}

func TestDecode(t *testing.T) {
	got, err := Decode("3a1b2c")
	if err != nil || got != "aaabcc" {
		t.Fatalf("Decode = %q, %v", got, err)
	}
}

func TestLongRun(t *testing.T) {
	in := "aaaaaaaaaaaa" // twelve
	if got := Encode(in); got != "9a3a" {
		t.Fatalf("Encode = %q, want 9a3a", got)
	}
	if got, err := Decode(Encode(in)); err != nil || got != in {
		t.Fatalf("round trip = %q, %v", got, err)
	}
}
