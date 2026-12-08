package redact

import "testing"

// Audit B-11: untrusted text cannot break out of its line or drive a terminal.
func TestPrintable(t *testing.T) {
	for in, want := range map[string]string{
		"plain title":                    "plain title",
		"čćžšđ and 日本語 stay":             "čćžšđ and 日本語 stay",
		"x\nverdict    verified":         "x verdict    verified",
		"x\r\n\ty":                       "x   y",
		"a\x1b[1A\x1b[2Kverdict":         "a [1A [2Kverdict",
		"bell\x07 del\x7f c1\u009b done": "bell  del  c1  done",
		"sep line para":                  "sep line para",
	} {
		if got := Printable(in); got != want {
			t.Errorf("Printable(%q) = %q, want %q", in, got, want)
		}
	}
}
