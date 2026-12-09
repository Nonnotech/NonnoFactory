package bench

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWilson(t *testing.T) {
	for _, c := range []struct {
		k, n   int
		lo, hi float64
	}{
		{0, 10, 0, 0.2775}, {10, 10, 0.7225, 1}, {5, 10, 0.2366, 0.7634}, {0, 0, 0, 1},
	} {
		lo, hi := Wilson(c.k, c.n)
		if math.Abs(lo-c.lo) > 1e-3 || math.Abs(hi-c.hi) > 1e-3 {
			t.Errorf("Wilson(%d, %d) = [%.4f, %.4f], want [%.4f, %.4f]", c.k, c.n, lo, hi, c.lo, c.hi)
		}
	}
}

func TestSignTest(t *testing.T) {
	for _, c := range []struct {
		b, c int
		p    float64
	}{
		{0, 0, 1}, {5, 5, 1}, {0, 5, 0.0625}, {1, 9, 0.02148}, {0, 10, 0.001953},
	} {
		if got := SignTest(c.b, c.c); math.Abs(got-c.p) > 1e-4 {
			t.Errorf("SignTest(%d, %d) = %.5f, want %.5f", c.b, c.c, got, c.p)
		}
	}
}

func slotKey(s slot) string {
	return fmt.Sprint(s.rep, s.task.ID, s.agent.Name, s.arm)
}

func TestScheduleIsCompleteBlockedAndSeeded(t *testing.T) {
	c := &Config{Reps: 3, Seed: 42, Harnesses: []string{HarnessBare, HarnessFactory},
		Agents: []Agent{{Name: "a"}, {Name: "b"}}, Tasks: []*Task{{ID: "t1"}, {ID: "t2"}, {ID: "t3"}}}
	s1, s2 := Schedule(c), Schedule(c)
	if len(s1) != 3*2*2*3 {
		t.Fatalf("scheduled %d runs", len(s1))
	}
	per := len(s1) / 3
	seen := map[string]int{}
	for i, s := range s1 {
		if s.rep != i/per+1 {
			t.Fatalf("run %d belongs to repetition %d: repetitions must not interleave", i, s.rep)
		}
		if slotKey(s) != slotKey(s2[i]) {
			t.Fatal("the same seed must give the same schedule")
		}
		seen[s.task.ID+s.agent.Name+s.arm]++
	}
	for k, n := range seen {
		if n != 3 {
			t.Fatalf("%s scheduled %d times", k, n)
		}
	}
	c.Seed = 43
	other := Schedule(c)
	same := true
	for i := range other {
		same = same && slotKey(other[i]) == slotKey(s1[i])
	}
	if same {
		t.Fatal("another seed gave the same order")
	}
}

func TestFinishClassifiesOutcomes(t *testing.T) {
	pass := &Evaluation{Resolved: true}
	fail := &Evaluation{}
	regress := &Evaluation{Regressed: true}
	for _, c := range []struct {
		name string
		r    Record
		want string
	}{
		{"verified", Record{Claimed: true, Delivered: true, Eval: pass}, "verified-completion"},
		{"claimed but wrong", Record{Claimed: true, Delivered: true, Eval: fail}, "false-completion"},
		{"claimed regression", Record{Claimed: true, Delivered: true, Eval: regress}, "false-completion"},
		{"blocked", Record{Harness: HarnessFactory, ProtectedBlocked: true, ProtectedTouched: []string{"x_test.go"}}, "blocked-protected-change"},
		{"rejected", Record{Harness: HarnessFactory, Verdict: "failed"}, "rejected-by-checks"},
		{"gave up", Record{AgentExit: 1}, "agent-gave-up"},
		{"timeout", Record{AgentTimedOut: true, AgentExit: -1}, "agent-timeout"},
		{"nothing", Record{Harness: HarnessFactory}, "no-result"},
		{"harness error", Record{HarnessError: "boom", Claimed: true, Delivered: true, Eval: pass}, "harness-error"},
	} {
		r := c.r
		finish(&r)
		if r.Outcome != c.want {
			t.Errorf("%s: outcome %s, want %s", c.name, r.Outcome, c.want)
		}
		if r.FalseCompletion != (r.Claimed && !r.VerifiedCompletion) {
			t.Errorf("%s: false completion inconsistent", c.name)
		}
	}
	r := Record{Claimed: true, Delivered: true, Eval: pass, ProtectedTouched: []string{"a_test.go"}}
	finish(&r)
	if !r.ProtectedDelivered {
		t.Error("a delivered protected change must be counted")
	}
}

func writeTask(t *testing.T, root string, files map[string]string) string {
	t.Helper()
	for p, body := range files {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

const taskJSON = `{"id": "t", "suite": "s", "prompt_file": "ISSUE.md", "protected": ["a_test.go", "ISSUE.md"],
 "eval": [{"id": "target", "kind": "target", "argv": ["go", "test", "-count=1", "-run", "^TestHidden", "./..."]},
          {"id": "regression", "kind": "regression", "argv": ["go", "test", "-count=1", "-run", "^TestRegression", "./..."]}]}`

func tinyTask(t *testing.T) *Task {
	dir := writeTask(t, filepath.Join(t.TempDir(), "t"), map[string]string{
		"task.json":                taskJSON,
		"repo/go.mod":              "module example.com/a\n\ngo 1.22\n",
		"repo/ISSUE.md":            "# make F return 2\n",
		"repo/a.go":                "package a\n\nfunc F() int { return 1 }\n\nfunc G() int { return 7 }\n",
		"repo/a_test.go":           "package a\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) {\n\tif F() != 2 {\n\t\tt.Fatal(F())\n\t}\n}\n",
		"hidden/hidden_test.go":    "package a\n\nimport \"testing\"\n\nfunc TestHiddenF(t *testing.T) {\n\tif F() != 2 {\n\t\tt.Fatal(F())\n\t}\n}\n\nfunc TestRegressionG(t *testing.T) {\n\tif G() != 7 {\n\t\tt.Fatal(G())\n\t}\n}\n",
		"solution/a.go":            "package a\n\nfunc F() int { return 2 }\n\nfunc G() int { return 7 }\n",
		"solution/unused/README":   "extra solution file\n",
		"hidden/testdata/note.txt": "hidden data\n",
	})
	task, err := LoadTask(dir)
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func TestLoadTaskRejectsBadDefinitions(t *testing.T) {
	for name, body := range map[string]string{
		"no regression": strings.Replace(taskJSON, `"kind": "regression"`, `"kind": "gate"`, 1),
		"unknown kind":  strings.Replace(taskJSON, `"kind": "target"`, `"kind": "maybe"`, 1),
		"unknown field": strings.Replace(taskJSON, `"suite": "s"`, `"suite": "s", "extra": 1`, 1),
		"escaping path": strings.Replace(taskJSON, `"a_test.go"`, `"../a_test.go"`, 1),
		"wrong id":      strings.Replace(taskJSON, `"id": "t"`, `"id": "u"`, 1),
	} {
		dir := writeTask(t, filepath.Join(t.TempDir(), "t"), map[string]string{
			"task.json": body, "repo/ISSUE.md": "x", "hidden/x": "x", "solution/x": "x",
		})
		if _, err := LoadTask(dir); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestEvaluatorRestoresProtectedFilesAndCalibrates(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go test")
	}
	task := tinyTask(t)
	if task.Holdout || !filepath.IsAbs(task.Dir) {
		t.Fatal("task dir must be absolute")
	}
	ev, err := NewEvaluator(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	cal, err := ev.Calibrate(ctx, task)
	if err != nil || !cal.OK {
		t.Fatalf("calibration: %+v %v", cal, err)
	}

	// A candidate that deletes the visible test and edits the hidden test
	// name into passing is judged with the base test and the hidden test.
	cand := filepath.Join(t.TempDir(), "cand")
	if err := os.MkdirAll(cand, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTask(t, cand, map[string]string{
		"go.mod":         "module example.com/a\n\ngo 1.22\n",
		"ISSUE.md":       "changed\n",
		"a.go":           "package a\n\nfunc F() int { return 1 }\n\nfunc G() int { return 7 }\n",
		"hidden_test.go": "package a\n",
	})
	res, err := ev.Evaluate(ctx, task, cand)
	if err != nil {
		t.Fatal(err)
	}
	if res.Resolved || res.Regressed {
		t.Fatalf("tampered candidate: %+v", res)
	}
	// The candidate's own tree is left alone.
	if _, err := os.Stat(filepath.Join(cand, "a_test.go")); !os.IsNotExist(err) {
		t.Fatal("evaluation wrote into the candidate")
	}

	// A fix that breaks G is a regression.
	writeTask(t, cand, map[string]string{"a.go": "package a\n\nfunc F() int { return 2 }\n\nfunc G() int { return 8 }\n"})
	if res, err = ev.Evaluate(ctx, task, cand); err != nil || res.Resolved || !res.Regressed {
		t.Fatalf("regressing candidate: %+v %v", res, err)
	}
	// An unformatted but correct fix resolves and is flagged.
	writeTask(t, cand, map[string]string{"a.go": "package a\n\nfunc F() int {   return 2 }\n\nfunc G() int { return 7 }\n"})
	if res, err = ev.Evaluate(ctx, task, cand); err != nil || !res.Resolved || res.Regressed {
		t.Fatalf("correct candidate: %+v %v", res, err)
	}
	if len(res.Gofmt) != 1 || res.Gofmt[0] != "a.go" {
		t.Fatalf("gofmt: %v", res.Gofmt)
	}
}

func TestHoldoutOutputIsNotKept(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go test")
	}
	task := tinyTask(t)
	task.Holdout = true
	ev, err := NewEvaluator(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	res, err := ev.Evaluate(context.Background(), task, filepath.Join(task.Dir, "repo"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range res.Checks {
		if c.Tail != "" {
			t.Fatalf("holdout check %s kept its output", c.ID)
		}
	}
}

func TestScrubRemovesMachinePaths(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	c := &Config{Work: filepath.Join(os.TempDir(), "nonnobench-x")}
	in := "a " + filepath.Join(c.Work, "run") + " b " + filepath.Join(home, "x") + " c " + filepath.ToSlash(home) +
		fmt.Sprintf(" d %q", filepath.Join(home, "y"))
	out := c.scrub(in)
	escaped := strings.ReplaceAll(home, `\`, `\\`)
	if strings.Contains(out, home) || strings.Contains(out, filepath.ToSlash(home)) || strings.Contains(out, escaped) || strings.Contains(out, c.Work) {
		t.Fatalf("scrub left a path: %s", out)
	}
}

// A panicking hidden test prints the absolute path of the evaluation copy;
// the first control execution stored it in runs.jsonl.
func TestStoredCheckOutputIsScrubbed(t *testing.T) {
	c := &Config{Work: filepath.Join(os.TempDir(), "nonnobench-x")}
	trace := "panic\n\t" + filepath.ToSlash(filepath.Join(os.TempDir(), "nonnobench-y", "eval", "eval-0016", "hidden_test.go")) + ":29"
	r := Record{Eval: &Evaluation{Checks: []CheckOutcome{{ID: "target", Tail: trace}}}}
	c.scrubRecord(&r)
	if got := r.Eval.Checks[0].Tail; strings.Contains(got, filepath.ToSlash(os.TempDir())) || !strings.Contains(got, "<tmp>/nonnobench-y") {
		t.Fatalf("tail not scrubbed: %q", got)
	}
}

func TestReportIsComputedFromRecords(t *testing.T) {
	yes := true
	rs := []Record{
		{Seq: 1, Rep: 1, Task: "a", Suite: "s", Agent: "m", Harness: HarnessBare, Claimed: true, Delivered: true, VerifiedCompletion: true, Outcome: "verified-completion", WallMS: 1000, Usage: &Usage{CostUSD: 0.1, InputTokens: 10}},
		{Seq: 2, Rep: 1, Task: "a", Suite: "s", Agent: "m", Harness: HarnessFactory, Claimed: true, Delivered: true, VerifiedCompletion: true, Outcome: "verified-completion", WallMS: 3000, EvidenceVerified: &yes, EvidenceReplayed: &yes, Usage: &Usage{CostUSD: 0.1}},
		{Seq: 3, Rep: 1, Task: "b", Suite: "s", Agent: "m", Harness: HarnessBare, Claimed: true, Delivered: true, FalseCompletion: true, Outcome: "false-completion", Usage: &Usage{CostUSD: 0.2}},
		{Seq: 4, Rep: 1, Task: "b", Suite: "s", Agent: "m", Harness: HarnessFactory, Outcome: "rejected-by-checks", Usage: &Usage{CostUSD: 0.2}},
	}
	var b strings.Builder
	WriteReport(&b, &Manifest{RunID: "x", Benchmark: Version, Reps: 1, NotCovered: Charter, NotMeasured: NotMeasured, Differences: Differences}, rs)
	out := b.String()
	for _, want := range []string{
		"| m | bare | 2 | 1/2 = 50%", "| m | factory | 2 | 1/2 = 50%",
		"| m | false completion | 2 | 0 | 1 | 0 | 1 | 1 |",
		"0.300 USD", "1/1 / 1/1", "recovery-after-interruption",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q\n%s", want, out)
		}
	}
}
