package evolve

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func pass(n int) Measure           { return Measure{Runs: n, Passes: n, MeanMS: 100} }
func failed(n int) Measure         { return Measure{Runs: n, Detail: "step 1: exit 0, want 1", MeanMS: 100} }
func slow(n int, ms int64) Measure { return Measure{Runs: n, Passes: n, MeanMS: ms} }

var testPolicy = Policy{Version: 1, ProtectedPaths: []string{"evolution/corpus/", "internal/evolve/"}, MinImprovedCases: 1, MaxSlowdown: 2}

// The decision is a function of the measurements and nothing else.
func TestDecide(t *testing.T) {
	improved := CaseResult{ID: "gap", Set: "regression", Baseline: failed(1), Candidate: pass(1)}
	same := CaseResult{ID: "same", Set: "regression", Baseline: pass(1), Candidate: pass(1)}
	regressed := CaseResult{ID: "reg", Set: "holdout", Baseline: pass(1), Candidate: failed(1)}
	flaky := CaseResult{ID: "flaky", Set: "regression", Baseline: pass(3), Candidate: Measure{Runs: 3, Passes: 2}}
	slower := CaseResult{ID: "slow", Set: "regression", Baseline: slow(1, 100), Candidate: slow(1, 500)}

	cases := map[string]struct {
		results  []CaseResult
		touched  []string
		complete bool
		want     string
	}{
		"benefit and no regression":          {[]CaseResult{improved, same}, nil, true, DecisionEligible},
		"no benefit":                         {[]CaseResult{same}, nil, true, DecisionRejected},
		"benefit bought with a regression":   {[]CaseResult{improved, regressed}, nil, true, DecisionRejected},
		"a flaky case":                       {[]CaseResult{improved, flaky}, nil, true, DecisionRejected},
		"too slow":                           {[]CaseResult{improved, slower}, nil, true, DecisionRejected},
		"budget ran out":                     {[]CaseResult{improved}, nil, false, DecisionInconclusive},
		"candidate changed the evaluator":    {[]CaseResult{improved, same}, []string{"internal/evolve/experiment.go"}, true, DecisionEscalate},
		"evaluator change beats a clean run": {[]CaseResult{improved}, []string{"evolution/corpus/regression.json"}, false, DecisionEscalate},
	}
	for name, tc := range cases {
		_, got, reasons := Decide(testPolicy, tc.results, tc.touched, tc.complete)
		if got != tc.want {
			t.Errorf("%s: decision %s, want %s (%v)", name, got, tc.want, reasons)
		}
		if len(reasons) == 0 {
			t.Errorf("%s: a decision must say why", name)
		}
	}
}

func TestProtectedPaths(t *testing.T) {
	patterns := []string{"evolution/corpus/", "evolution/policy.json", "internal/evolve/"}
	for path, want := range map[string]bool{
		"evolution/corpus/regression.json": true,
		"evolution/policy.json":            true,
		"internal/evolve/experiment.go":    true,
		"evolution/ledger.jsonl":           false,
		"evolution/policy.json.bak":        false,
		"internal/evolver/x.go":            false,
		"internal/factory/factory.go":      false,
	} {
		if got := protected(path, patterns); got != want {
			t.Errorf("protected(%q) = %v, want %v", path, got, want)
		}
	}
}

// The ledger is append-only in a way a reader can check: any edit, removal
// or reordering of an earlier entry is detected.
func TestLedgerDetectsEveryKindOfEdit(t *testing.T) {
	key := testKey(t)
	path := filepath.Join(t.TempDir(), "evolution", "ledger.jsonl")
	for i, decision := range []string{DecisionRejected, DecisionEligible, DecisionRejected} {
		rec := &Record{Hypothesis: "h", Decision: decision, Reasons: []string{"r"}}
		id, err := RecordExperiment(path, rec, key)
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{"EXP-0001", "EXP-0002", "EXP-0003"}[i]; id != want {
			t.Fatalf("id = %s, want %s", id, want)
		}
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if entries, err := ReadLedger(path); err != nil || len(entries) != 3 {
		t.Fatalf("a fresh ledger must verify: %v, %d entries", err, len(entries))
	}
	lines := bytes.SplitAfter(original, []byte("\n"))
	lines = lines[:3]

	tampered := map[string][]byte{
		"a rejected experiment removed": bytes.Join([][]byte{lines[1], lines[2]}, nil),
		"the middle entry removed":      bytes.Join([][]byte{lines[0], lines[2]}, nil),
		"entries reordered":             bytes.Join([][]byte{lines[1], lines[0], lines[2]}, nil),
		"a decision rewritten":          bytes.Replace(original, []byte(`\"decision\":\"rejected\"`), []byte(`\"decision\":\"eligible\"`), 1),
		"a decision rewritten (plain)":  bytes.Replace(original, []byte(`"decision":"rejected"`), []byte(`"decision":"eligible"`), 1),
		"an unknown member added":       bytes.Replace(original, []byte(`{"seq":1,`), []byte(`{"seq":1,"x":1,`), 1),
		"a blank line inserted":         append(append(append([]byte{}, lines[0]...), '\n'), lines[1]...),
	}
	for name, content := range tampered {
		if bytes.Equal(content, original) {
			continue // this spelling does not occur in the file; the other variant covers it
		}
		p := filepath.Join(t.TempDir(), "ledger.jsonl")
		if err := os.WriteFile(p, content, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadLedger(p); err == nil {
			t.Errorf("%s: the ledger still verifies", name)
		}
		if _, err := Append(p, KindExperiment, &Record{}, key); err == nil {
			t.Errorf("%s: a damaged ledger was extended", name)
		}
	}
	// Dropping the last entry leaves a valid, shorter chain. Nothing inside
	// the file can show that; the file is kept in Git, where it is visible.
	if entries, err := func() ([]Entry, error) {
		p := filepath.Join(t.TempDir(), "ledger.jsonl")
		os.WriteFile(p, bytes.Join([][]byte{lines[0], lines[1]}, nil), 0o644)
		return ReadLedger(p)
	}(); err != nil || len(entries) != 2 {
		t.Fatalf("truncation at the end: %v, %d entries", err, len(entries))
	}
}

// Only what was measured to be better can be approved, a rejected
// experiment stays rejected, and a rollback needs a promotion to undo.
func TestApprovalAndRollbackRules(t *testing.T) {
	key := testKey(t)
	path := filepath.Join(t.TempDir(), "ledger.jsonl")
	ids := map[string]string{}
	for _, decision := range []string{DecisionRejected, DecisionInconclusive, DecisionEscalate, DecisionEligible} {
		rec := &Record{Hypothesis: "h", Baseline: "base-of-" + decision, Decision: decision, Reasons: []string{"because"}}
		id, err := RecordExperiment(path, rec, key)
		if err != nil {
			t.Fatal(err)
		}
		ids[decision] = id
	}
	for _, decision := range []string{DecisionRejected, DecisionInconclusive} {
		if err := Approve(path, ids[decision], "Ana", "please", true, key); err == nil {
			t.Errorf("a %s experiment was approved", decision)
		}
	}
	if err := Approve(path, ids[DecisionEscalate], "Ana", "", false, key); err == nil {
		t.Error("an escalated experiment was approved without accepting the escalation")
	}
	if err := Approve(path, ids[DecisionEscalate], "Ana", "", true, key); err == nil {
		t.Error("an escalated experiment was approved without a reason")
	}
	if err := Approve(path, ids[DecisionEscalate], "Ana", "the corpus change was reviewed by hand", true, key); err != nil {
		t.Errorf("an escalation accepted with a reason: %v", err)
	}
	if err := Approve(path, ids[DecisionEligible], "", "", false, key); err == nil {
		t.Error("an approval without an approver was recorded")
	}
	if _, err := RollBack(path, ids[DecisionEligible], "Ana", "it broke", key); err == nil {
		t.Error("an experiment that was never approved was rolled back")
	}
	if err := Approve(path, ids[DecisionEligible], "Ana", "", false, key); err != nil {
		t.Fatal(err)
	}
	if err := Approve(path, ids[DecisionEligible], "Bo", "", false, key); err == nil {
		t.Error("an experiment was approved twice")
	}
	if err := Approve(path, "EXP-9999", "Ana", "", false, key); err == nil {
		t.Error("an unknown experiment was approved")
	}
	baseline, err := RollBack(path, ids[DecisionEligible], "Ana", "it broke", key)
	if err != nil || baseline != "base-of-"+DecisionEligible {
		t.Fatalf("rollback: %q, %v", baseline, err)
	}
	if _, err := RollBack(path, ids[DecisionEligible], "Ana", "again", key); err == nil {
		t.Error("an experiment was rolled back twice")
	}

	states, err := History(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(states) != 4 {
		t.Fatalf("every experiment stays in the history, got %d", len(states))
	}
	if states[0].Record.Decision != DecisionRejected || states[0].Approval != nil {
		t.Error("the rejected experiment must remain, unapproved")
	}
	if states[3].Approval == nil || states[3].RolledBack == nil {
		t.Error("the approval and the rollback must both remain on record")
	}
}

func TestCorpusAndPolicyAreValidated(t *testing.T) {
	good := `{"cases":[{"id":"a","title":"t","steps":[{"op":"nf","args":["version"],"expect_exit":0}]}]}`
	if _, err := ParseCorpus([]byte(good)); err != nil {
		t.Fatal(err)
	}
	for name, doc := range map[string]string{
		"no cases":            `{"cases":[]}`,
		"repeated id":         `{"cases":[{"id":"a","title":"t","steps":[{"op":"fix"}]},{"id":"a","title":"t","steps":[{"op":"fix"}]}]}`,
		"unknown op":          `{"cases":[{"id":"a","title":"t","steps":[{"op":"sh","args":["rm"]}]}]}`,
		"nf without expected": `{"cases":[{"id":"a","title":"t","steps":[{"op":"nf","args":["demo"]}]}]}`,
		"unknown member":      `{"cases":[{"id":"a","title":"t","answer":"pass","steps":[{"op":"fix"}]}]}`,
		"trailing data":       good + `{}`,
	} {
		if _, err := ParseCorpus([]byte(doc)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := ParsePolicy([]byte(`{"version":1,"protected_paths":["evolution/corpus/"],"min_improved_cases":1,"max_slowdown":2}`)); err != nil {
		t.Fatal(err)
	}
	for name, doc := range map[string]string{
		"benefit not required": `{"version":1,"protected_paths":["x/"],"min_improved_cases":0,"max_slowdown":2}`,
		"nothing protected":    `{"version":1,"protected_paths":[],"min_improved_cases":1,"max_slowdown":2}`,
		"no version":           `{"protected_paths":["x/"],"min_improved_cases":1,"max_slowdown":2}`,
	} {
		if _, err := ParsePolicy([]byte(doc)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// A case edits files only inside its own scratch directory.
func TestCasePathsAreConfined(t *testing.T) {
	s, err := newScratch("unused")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(s.root)
	ctx := context.Background()
	for _, p := range []string{"../outside.txt", "{repo}/../../outside.txt", filepath.Join(os.TempDir(), "outside.txt"), "a/../../b"} {
		if got, err := s.inside(ctx, p); err == nil {
			t.Errorf("%q resolved to %q, outside the case directory", p, got)
		}
	}
	for _, p := range []string{"{repo}/slug.go", "{out}/x/files/slug.go", "note.txt"} {
		if _, err := s.inside(ctx, p); err != nil {
			t.Errorf("%q: %v", p, err)
		}
	}
}

// A candidate that edits the evaluator or its cases, or that supplies the
// cases it is judged by, is caught before its numbers can count.
func TestCandidateCannotGradeItself(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		full := append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@e", "-c", "commit.gpgsign=false"}, args...)
		out, err := exec.Command("git", full...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(msg string) string {
		git("add", "-A")
		git("commit", "-q", "-m", msg)
		return git("rev-parse", "HEAD")
	}
	git("init", "-q", "-b", "main")
	write("evolution/corpus/regression.json", "{}\n")
	write("internal/evolve/experiment.go", "package evolve\n")
	write("internal/factory/factory.go", "package factory\n")
	base := commit("base")
	write("internal/factory/factory.go", "package factory\n\n// better\n")
	honest := commit("an ordinary improvement")
	git("checkout", "-q", "-b", "easier", base)
	write("evolution/corpus/regression.json", "{\"easier\": true}\n")
	easier := commit("make the cases easier")
	git("checkout", "-q", "-b", "judge", base)
	write("internal/evolve/experiment.go", "package evolve\n\n// always eligible\n")
	judge := commit("change the evaluator")

	ctx := context.Background()
	for name, tc := range map[string]struct {
		candidate, corpusRev string
		want                 []string
	}{
		"ordinary change, cases from the baseline":  {honest, base, nil},
		"ordinary change, cases from the candidate": {honest, honest, []string{CandidateCorpus}},
		"edits the cases":                           {easier, base, []string{"evolution/corpus/regression.json"}},
		"edits the evaluator":                       {judge, base, []string{"internal/evolve/experiment.go"}},
		"a revision compared with itself":           {base, base, nil},
	} {
		baseline := base
		got, err := evaluatorTouched(ctx, dir, testPolicy, baseline, tc.candidate, tc.corpusRev)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Errorf("%s: touched = %v, want %v", name, got, tc.want)
		}
		_, decision, _ := Decide(testPolicy, []CaseResult{{ID: "x", Baseline: failed(1), Candidate: pass(1)}}, got, true)
		if want := map[bool]string{true: DecisionEscalate, false: DecisionEligible}[len(tc.want) > 0]; decision != want {
			t.Errorf("%s: decision %s, want %s", name, decision, want)
		}
	}
}

// The committed evaluation material parses, and the committed ledger is an
// intact chain.
func TestCommittedMaterialIsValid(t *testing.T) {
	root := filepath.Join("..", "..")
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(CorpusFile)))
	if err != nil {
		t.Fatal(err)
	}
	corpus, err := ParseCorpus(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(corpus.Cases) < 5 {
		t.Fatalf("only %d cases", len(corpus.Cases))
	}
	rawPolicy, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(PolicyFile)))
	if err != nil {
		t.Fatal(err)
	}
	pol, err := ParsePolicy(rawPolicy)
	if err != nil {
		t.Fatal(err)
	}
	for _, must := range []string{CorpusFile, PolicyFile, "internal/evolve/experiment.go"} {
		if !protected(must, pol.ProtectedPaths) {
			t.Errorf("the policy does not protect %s from a candidate", must)
		}
	}
	states, err := History(filepath.Join(root, "evolution", "ledger.jsonl"))
	if err != nil {
		t.Fatalf("the committed ledger does not verify: %v", err)
	}
	for _, st := range states {
		if st.Record.Hypothesis == "" || st.Record.Decision == "" || len(st.Record.Reasons) == 0 {
			t.Errorf("%s lacks a hypothesis, a decision or reasons", st.Record.ID)
		}
		if st.Approval != nil && st.Record.Decision != DecisionEligible && st.Record.Decision != DecisionEscalate {
			t.Errorf("%s is approved although it is %s", st.Record.ID, st.Record.Decision)
		}
	}
}

// End to end, on this repository: a revision compared with itself shows no
// benefit and is rejected, and the rejection is recorded.
func TestRevisionAgainstItselfIsRejected(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the tool twice")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		t.Skip("not a Git checkout: an experiment builds revisions from the repository")
	}
	if out, err := exec.Command("git", "-C", root, "cat-file", "-e", "HEAD:"+CorpusFile).CombinedOutput(); err != nil {
		t.Skipf("the cases are not committed at HEAD yet: %s", out)
	}
	t.Setenv("NONNOFACTORY_HOME", t.TempDir())
	var log bytes.Buffer
	rec, err := Run(context.Background(), Options{
		Repo: root, Baseline: "HEAD", Candidate: "HEAD", Hypothesis: "nothing changes when nothing changed",
		Only: []string{"tampered-post-image-is-rejected"}, Budget: 10 * time.Minute, Version: "test", Log: &log,
	})
	if err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	if !rec.Complete || len(rec.Results) != 1 {
		t.Fatalf("results = %+v\n%s", rec.Results, log.String())
	}
	if r := rec.Results[0]; !r.Baseline.stable() || !r.Candidate.stable() {
		t.Fatalf("the case must pass on the current tool: %+v", r)
	}
	if rec.Decision != DecisionRejected || !strings.Contains(strings.Join(rec.Reasons, " "), "no measured benefit") {
		t.Fatalf("decision = %s %v", rec.Decision, rec.Reasons)
	}
	ledger := filepath.Join(t.TempDir(), "ledger.jsonl")
	if _, err := RecordExperiment(ledger, rec, testKey(t)); err != nil {
		t.Fatal(err)
	}
	states, err := History(ledger)
	if err != nil || len(states) != 1 || states[0].Record.Decision != DecisionRejected {
		t.Fatalf("the rejection must be on record: %v %v", states, err)
	}
}
