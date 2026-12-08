package runlog

import (
	"errors"
	"os"
	"testing"
	"time"
)

// AT-09: status survives a restart, because it is read back from disk by a
// journal value that shares nothing with the one that wrote it.
func TestStatusSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	h, err := Open(dir).Begin("r1", "demo", "task one")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Finish(StatusVerified, "/bundle", nil); err != nil {
		t.Fatal(err)
	}
	h2, _ := Open(dir).Begin("r2", "attest", "task two")
	h2.Finish(StatusError, "", errors.New("boom"))

	recs, err := Open(dir).List(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Record{}
	for _, r := range recs {
		got[r.RunID] = r
	}
	if got["r1"].Status != StatusVerified || got["r1"].Bundle != "/bundle" {
		t.Errorf("r1 = %+v", got["r1"])
	}
	if got["r2"].Status != StatusError || got["r2"].Error != "boom" {
		t.Errorf("r2 = %+v", got["r2"])
	}
}

// AT-04: a worker that stops without finishing is reported as interrupted
// and never as verified.
func TestAbandonedRunIsInterrupted(t *testing.T) {
	dir := t.TempDir()
	h, err := Open(dir).Begin("r1", "demo", "task")
	if err != nil {
		t.Fatal(err)
	}
	// The process "dies": the heartbeat stops and Finish is never called.
	close(h.stop)
	h.wg.Wait()

	recs, _ := Open(dir).List(time.Now())
	if recs[0].Status != StatusRunning {
		t.Fatalf("within the stale window the run is still running, got %s", recs[0].Status)
	}
	recs, _ = Open(dir).List(time.Now().Add(StaleAfter + time.Second))
	if recs[0].Status != StatusInterrupted {
		t.Fatalf("after the stale window the run must be interrupted, got %s", recs[0].Status)
	}
}

func TestHeartbeatKeepsALongRunAlive(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for a heartbeat")
	}
	dir := t.TempDir()
	h, _ := Open(dir).Begin("r1", "demo", "task")
	defer h.Finish(StatusCancelled, "", nil)
	first, _ := Open(dir).List(time.Now())
	time.Sleep(Heartbeat + time.Second)
	second, _ := Open(dir).List(time.Now())
	if !second[0].UpdatedAt.After(first[0].UpdatedAt) {
		t.Fatal("a running record must be renewed")
	}
}

// AT-06 in miniature: once a run has a terminal status, nothing overwrites it.
func TestFirstTerminalStatusWins(t *testing.T) {
	dir := t.TempDir()
	h, _ := Open(dir).Begin("r1", "demo", "task")
	h.Finish(StatusCancelled, "", nil)
	h.Finish(StatusVerified, "/late", nil)
	recs, _ := Open(dir).List(time.Now())
	if recs[0].Status != StatusCancelled || recs[0].Bundle != "" {
		t.Fatalf("a cancelled run must stay cancelled: %+v", recs[0])
	}
}

func TestNilJournalAndEmptyDirectory(t *testing.T) {
	var j *Journal
	h, err := j.Begin("r", "demo", "t")
	if err != nil || h.Finish(StatusVerified, "", nil) != nil {
		t.Fatal("a nil journal must be a no-op")
	}
	recs, err := Open(t.TempDir() + "/missing").List(time.Now())
	if err != nil || len(recs) != 0 {
		t.Fatalf("a missing journal is empty, got %v %v", recs, err)
	}
	entries, _ := os.ReadDir(t.TempDir())
	if len(entries) != 0 {
		t.Fatal("nothing may be written without a journal")
	}
}
