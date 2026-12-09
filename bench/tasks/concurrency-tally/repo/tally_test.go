package tally

import (
	"sync"
	"testing"
)

func TestAddGet(t *testing.T) {
	c := New()
	c.Add("a", 2)
	c.Add("a", 3)
	if got := c.Get("a"); got != 5 {
		t.Fatalf("Get = %d, want 5", got)
	}
}

func TestConcurrentAdd(t *testing.T) {
	c := New()
	var wg sync.WaitGroup
	for g := 0; g < 50; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 2000; i++ {
				c.Add("hits", 1)
			}
		}()
	}
	wg.Wait()
	if got := c.Get("hits"); got != 100000 {
		t.Fatalf("Get = %d, want 100000", got)
	}
}
