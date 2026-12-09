// Package tally counts events by name.
package tally

import "sync"

// Counter holds one count per name. Create it with New. It is safe for
// concurrent use.
type Counter struct {
	mu     sync.Mutex
	counts map[string]int
}

// New returns an empty counter.
func New() *Counter {
	return &Counter{counts: map[string]int{}}
}

// Add adds n to the count of name.
func (c *Counter) Add(name string, n int) {
	c.mu.Lock()
	c.counts[name] += n
	c.mu.Unlock()
}

// Get returns the count of name, or 0.
func (c *Counter) Get(name string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.counts[name]
}

// Snapshot returns a copy of the counts as they are now.
func (c *Counter) Snapshot() map[string]int {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[string]int, len(c.counts))
	for k, v := range c.counts {
		out[k] = v
	}
	return out
}
