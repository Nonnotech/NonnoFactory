// Package slug is a NonnoFactory demo fixture. It contains a deliberate,
// ordinary bug so that a real test fails on the pinned base.
package slug

import "strings"

// Slugify turns a title into a lowercase, dash-separated URL slug.
func Slugify(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			continue
		}
		b.WriteByte('-')
	}
	return b.String()
}
