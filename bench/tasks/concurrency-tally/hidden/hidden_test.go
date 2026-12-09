package tally

import (
	"strconv"
	"sync"
	"testing"
)

func TestHiddenSnapshotIsACopy(t *testing.T) {
	c := New()
	c.Add("a", 1)
	snap := c.Snapshot()
	c.Add("a", 1)
	c.Add("b", 1)
	if snap["a"] != 1 || len(snap) != 1 {
		t.Fatalf("snapshot changed after Add: %v", snap)
	}
	snap["a"] = 100
	if c.Get("a") != 2 {
		t.Fatalf("changing a snapshot changed the counter")
	}
}

func TestHiddenMixedConcurrentUse(t *testing.T) {
	c := New()
	var wg sync.WaitGroup
	for g := 0; g < 32; g++ {
		wg.Add(3)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 1000; i++ {
				c.Add("k"+strconv.Itoa(i%17), 1)
			}
		}(g)
		go func() {
			defer wg.Done()
			for i := 0; i < 300; i++ {
				_ = c.Get("k3")
			}
		}()
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				for k, v := range c.Snapshot() {
					if v < 0 || k == "" {
						t.Error("bad snapshot entry")
					}
				}
			}
		}()
	}
	wg.Wait()
	total := 0
	for _, v := range c.Snapshot() {
		total += v
	}
	if total != 32*1000 {
		t.Fatalf("total = %d, want %d", total, 32*1000)
	}
}

func TestRegressionSequentialUse(t *testing.T) {
	c := New()
	if c.Get("missing") != 0 {
		t.Fatal("missing name must count 0")
	}
	c.Add("a", 2)
	c.Add("a", -1)
	c.Add("b", 0)
	if c.Get("a") != 1 || c.Get("b") != 0 {
		t.Fatalf("got a=%d b=%d", c.Get("a"), c.Get("b"))
	}
	if s := New().Snapshot(); s == nil || len(s) != 0 {
		t.Fatalf("empty snapshot = %v", s)
	}
}
