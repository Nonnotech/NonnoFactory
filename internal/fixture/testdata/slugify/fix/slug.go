// Package slug is a NonnoFactory demo fixture. It contains a deliberate,
// ordinary bug so that a real test fails on the pinned base.
package slug

import "strings"

// Slugify turns a title into a lowercase, dash-separated URL slug.
// Runs of separators collapse to one dash; leading and trailing
// separators are dropped.
func Slugify(s string) string {
	var b strings.Builder
	pending := false
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if pending && b.Len() > 0 {
				b.WriteByte('-')
			}
			pending = false
			b.WriteRune(r)
			continue
		}
		pending = true
	}
	return b.String()
}
