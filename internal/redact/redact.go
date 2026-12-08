// Package redact removes credentials from captured output before it is
// stored as evidence.
//
// Redaction is pattern based and therefore best effort: it recognises common
// token formats and any literal values it is told about. It cannot recognise
// a secret that looks like ordinary text.
package redact

import (
	"bytes"
	"regexp"
	"sort"
)

type pattern struct {
	kind string
	re   *regexp.Regexp
	keep int // capture group to keep in front of the marker, 0 for none
}

var patterns = []pattern{
	{"private-key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----`), 0},
	{"github-token", regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{36,}\b`), 0},
	{"github-token", regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{22,}\b`), 0},
	{"aws-key-id", regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`), 0},
	{"api-key", regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}`), 0},
	{"google-api-key", regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`), 0},
	{"slack-token", regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}`), 0},
	{"jwt", regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`), 0},
	{"bearer-token", regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9._~+/=-]{16,}`), 1},
	{"url-credentials", regexp.MustCompile(`([a-z][a-z0-9+.-]*://[^/\s:@]+:)[^@\s/]+@`), 1},
}

// MinLiteral is the shortest literal value that is redacted. Shorter values
// would match too much ordinary text.
const MinLiteral = 8

// Secrets returns out with recognised credentials replaced by a marker.
// literals are exact values known to be secret, such as the contents of
// environment variables handed to a worker.
func Secrets(out []byte, literals ...string) []byte {
	// Longest first, so a secret that contains another is removed whole.
	sort.Slice(literals, func(i, j int) bool { return len(literals[i]) > len(literals[j]) })
	for _, lit := range literals {
		if len(lit) >= MinLiteral {
			out = bytes.ReplaceAll(out, []byte(lit), []byte("[REDACTED:value]"))
		}
	}
	for _, p := range patterns {
		marker := "[REDACTED:" + p.kind + "]"
		if p.keep == 1 {
			suffix := ""
			if p.kind == "url-credentials" {
				suffix = "@"
			}
			out = p.re.ReplaceAll(out, []byte("${1}"+marker+suffix))
		} else {
			out = p.re.ReplaceAll(out, []byte(marker))
		}
	}
	return out
}

// Printable returns s as one line that is safe to print and to store: line
// breaks, tabs and control characters, including the escape character that
// starts terminal control sequences, become spaces. Text from a commit, a
// task, a bundle or a worker is untrusted and goes through this before it
// reaches a terminal, a commit message or a client.
func Printable(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || r == 0x2028 || r == 0x2029 {
			r = ' '
		}
		out = append(out, r)
	}
	return string(out)
}
