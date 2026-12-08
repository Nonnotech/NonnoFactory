// Package runlog keeps a durable record of every run, so that the status of
// a run survives a restart and a run whose process died is reported as
// interrupted instead of being silently lost.
//
// Each run owns one file, replaced atomically on every update. A running
// process renews its record on a heartbeat; a record that says "running" but
// has not been renewed is a run whose worker is gone.
package runlog

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	StatusRunning     = "running"
	StatusVerified    = "verified"
	StatusFailed      = "failed"      // checks ran and did not pass
	StatusRejected    = "rejected"    // refused by scope policy
	StatusError       = "error"       // could not complete
	StatusCancelled   = "cancelled"   // stopped by the operator
	StatusInterrupted = "interrupted" // derived: the worker stopped renewing
)

// Heartbeat is how often a running record is renewed. StaleAfter is how long
// a running record may go without renewal before it counts as interrupted.
const (
	Heartbeat  = 2 * time.Second
	StaleAfter = 15 * time.Second
)

// Record is the durable state of one run.
type Record struct {
	RunID     string    `json:"run_id"`
	Kind      string    `json:"kind"`
	Task      string    `json:"task"`
	Status    string    `json:"status"`
	StartedAt time.Time `json:"started_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Bundle    string    `json:"bundle,omitempty"`
	Error     string    `json:"error,omitempty"`
}

// Journal is a directory of run records.
type Journal struct{ dir string }

// Open returns the journal stored in dir.
func Open(dir string) *Journal { return &Journal{dir: dir} }

func (j *Journal) write(r Record) error {
	if err := os.MkdirAll(j.dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	final := filepath.Join(j.dir, r.RunID+".json")
	tmp, err := os.CreateTemp(j.dir, r.RunID+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// On Windows the replace fails while another process has the record open
	// without sharing it for deletion: a reader, an indexer, a scanner. Those
	// let go within moments, so try again before giving up.
	for attempt := 0; ; attempt++ {
		err = os.Rename(tmp.Name(), final)
		if err == nil || attempt == 40 {
			return err
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// Handle is a run in progress.
type Handle struct {
	j    *Journal
	mu   sync.Mutex
	rec  Record
	done bool
	stop chan struct{}
	wg   sync.WaitGroup
}

// Begin records a run as running and starts renewing it. A nil journal
// returns a handle that records nothing.
func (j *Journal) Begin(runID, kind, task string) (*Handle, error) {
	if j == nil {
		return &Handle{done: true}, nil
	}
	now := time.Now().UTC()
	h := &Handle{j: j, stop: make(chan struct{}), rec: Record{
		RunID: runID, Kind: kind, Task: task, Status: StatusRunning, StartedAt: now, UpdatedAt: now,
	}}
	if err := j.write(h.rec); err != nil {
		return nil, fmt.Errorf("run journal: %w", err)
	}
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		t := time.NewTicker(Heartbeat)
		defer t.Stop()
		for {
			select {
			case <-h.stop:
				return
			case <-t.C:
				h.mu.Lock()
				if !h.done {
					h.rec.UpdatedAt = time.Now().UTC()
					h.j.write(h.rec)
				}
				h.mu.Unlock()
			}
		}
	}()
	return h, nil
}

// Finish records the terminal status of the run. Only the first call counts,
// so a late or duplicate completion cannot overwrite the outcome.
func (h *Handle) Finish(status, bundle string, cause error) error {
	h.mu.Lock()
	if h.done {
		h.mu.Unlock()
		return nil
	}
	h.done = true
	h.rec.Status, h.rec.Bundle, h.rec.UpdatedAt = status, bundle, time.Now().UTC()
	if cause != nil {
		h.rec.Error = cause.Error()
	}
	rec := h.rec
	h.mu.Unlock()
	close(h.stop)
	h.wg.Wait()
	return h.j.write(rec)
}

// List returns every run, newest first, as seen at time now. A record that
// cannot be read or parsed does not hide the others: it is named in bad.
func (j *Journal) List(now time.Time) (out []Record, bad []string, err error) {
	entries, err := os.ReadDir(j.dir)
	if os.IsNotExist(err) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(j.dir, e.Name()))
		if err != nil {
			bad = append(bad, e.Name()+": "+err.Error())
			continue
		}
		var r Record
		if err := json.Unmarshal(b, &r); err != nil || r.RunID == "" {
			bad = append(bad, e.Name()+": not a run record")
			continue
		}
		if r.Status == StatusRunning && now.Sub(r.UpdatedAt) > StaleAfter {
			r.Status = StatusInterrupted
		}
		out = append(out, r)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].StartedAt.After(out[b].StartedAt) })
	return out, bad, nil
}
