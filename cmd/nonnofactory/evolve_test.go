package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Nonnotech/NonnoFactory/internal/app"
	"github.com/Nonnotech/NonnoFactory/internal/evolve"
)

// Promotion is a person's decision. Without a terminal, which is how an
// agent, a script or a pipeline runs, approval is refused before anything
// is read from the ledger or written to it.
func TestApprovalNeedsAPersonAtATerminal(t *testing.T) {
	t.Setenv("NONNOFACTORY_HOME", t.TempDir())
	key, err := app.SigningKey()
	if err != nil {
		t.Fatal(err)
	}
	ledger := filepath.Join(t.TempDir(), "ledger.jsonl")
	id, err := evolve.RecordExperiment(ledger, &evolve.Record{
		Hypothesis: "h", Decision: evolve.DecisionEligible, Reasons: []string{"measured"},
	}, key)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(ledger)

	// cli passes a strings.Reader as standard input: not a terminal, even
	// though it supplies exactly the confirmation a person would type.
	code, _, errOut := cliWithInput(t, id+"\n", "evolve", "approve", id, "--approver", "an agent", "--ledger", ledger)
	if code != 1 || !strings.Contains(errOut, "not interactive") {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	after, _ := os.ReadFile(ledger)
	if string(after) != string(before) {
		t.Fatal("the ledger changed")
	}
	states, err := evolve.History(ledger)
	if err != nil || states[0].Approval != nil {
		t.Fatalf("an approval was recorded: %v", err)
	}
}

func TestEvolveUsage(t *testing.T) {
	for _, args := range [][]string{
		{"evolve"},
		{"evolve", "nope"},
		{"evolve", "run", "--baseline", "a"},
		{"evolve", "run", "--baseline", "a", "--candidate", "b"}, // no hypothesis
		{"evolve", "approve", "EXP-0001"},                        // no approver
		{"evolve", "rollback", "EXP-0001", "--by", "x"},          // no reason
	} {
		if code, _, _ := cli(t, args...); code != 2 {
			t.Errorf("%v: code %d, want 2", args, code)
		}
	}
	if code, out, _ := cli(t, "evolve", "log", "--ledger", filepath.Join(t.TempDir(), "none.jsonl")); code != 0 || !strings.Contains(out, "no experiments") {
		t.Errorf("log of an empty ledger: code %d, %q", code, out)
	}
}
