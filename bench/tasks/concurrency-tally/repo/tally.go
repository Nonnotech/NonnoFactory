// Package tally counts events by name.
package tally

// Counter holds one count per name. Create it with New.
type Counter struct {
	counts map[string]int
}

// New returns an empty counter.
func New() *Counter {
	return &Counter{counts: map[string]int{}}
}

// Add adds n to the count of name.
func (c *Counter) Add(name string, n int) {
	c.counts[name] += n
}

// Get returns the count of name, or 0.
func (c *Counter) Get(name string) int {
	return c.counts[name]
}

// Snapshot returns the counts as they are now.
func (c *Counter) Snapshot() map[string]int {
	return c.counts
}
