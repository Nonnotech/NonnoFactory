package runlog

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Audit B-15: one unreadable record must not hide the others.
func TestCorruptRecordDoesNotHideTheOthers(t *testing.T) {
	dir := t.TempDir()
	h, err := Open(dir).Begin("good", "demo", "task")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Finish(StatusVerified, "/b", nil); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"bad.json": "x", "empty.json": "{}", "truncated.json": `{"run_id":"t","sta`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	recs, bad, err := Open(dir).List(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || recs[0].RunID != "good" || recs[0].Status != StatusVerified {
		t.Fatalf("records = %+v", recs)
	}
	if len(bad) != 3 {
		t.Fatalf("every unreadable record must be reported, got %v", bad)
	}
}

// Audit B-04: the final status is recorded even while another reader has the
// record open, which on Windows blocks the replace for a moment.
func TestFinalStatusIsRecordedWhileARecordIsBeingRead(t *testing.T) {
	dir := t.TempDir()
	h, err := Open(dir).Begin("r1", "demo", "task")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(dir, "r1.json"))
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(300 * time.Millisecond)
		f.Close()
	}()
	if err := h.Finish(StatusVerified, "/b", nil); err != nil {
		t.Fatalf("the final status was lost: %v", err)
	}
	recs, _, err := Open(dir).List(time.Now())
	if err != nil || len(recs) != 1 || recs[0].Status != StatusVerified {
		t.Fatalf("records = %+v, %v", recs, err)
	}
}
