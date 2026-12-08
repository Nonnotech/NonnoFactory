package redact

import (
	"strings"
	"testing"
)

// AT-26: known secret formats never reach stored output.
func TestSecrets(t *testing.T) {
	secrets := []string{
		"ghp_" + strings.Repeat("a1B2", 9),
		"github_pat_" + strings.Repeat("x", 30),
		"AKIAIOSFODNN7EXAMPLE",
		"sk-ant-" + strings.Repeat("k", 40),
		"AIza" + strings.Repeat("g", 35),
		"xoxb-123456789012-abcdefghij",
		"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U",
		"-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXk\n-----END OPENSSH PRIVATE KEY-----",
		"literal-value-from-env",
	}
	in := "start\n"
	for _, s := range secrets {
		in += "token=" + s + " tail\n"
	}
	in += "Authorization: Bearer abcdefghijklmnop0123456789\n"
	in += "clone https://user:hunter2pass@example.com/repo.git\n"
	out := string(Secrets([]byte(in), "literal-value-from-env", "short"))

	for _, s := range append(secrets, "abcdefghijklmnop0123456789", "hunter2pass") {
		if strings.Contains(out, s) {
			t.Errorf("secret survived: %q", s)
		}
	}
	for _, want := range []string{"start", "tail", "Authorization: Bearer [REDACTED:bearer-token]",
		"https://user:[REDACTED:url-credentials]@example.com/repo.git", "[REDACTED:value]"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestOrdinaryOutputIsUntouched(t *testing.T) {
	in := "--- FAIL: TestSlugify (0.00s)\n    slug_test.go:15: got \"a--b\", want \"a-b\"\nsha256:018dbef8441c16790cbbe31615a20045a061215170c7d7fcf4ab31f6eca92561\nhttps://example.com/path?x=1\nshort\n"
	if out := string(Secrets([]byte(in), "short")); out != in {
		t.Errorf("ordinary output was changed:\n%s", out)
	}
}
