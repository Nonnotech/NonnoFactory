package bench

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strings"
	"time"
)

// TaskInfo identifies a task in the manifest. Holdout tasks are listed by
// id, suite and digest only.
type TaskInfo struct {
	ID      string `json:"id"`
	Suite   string `json:"suite"`
	Digest  string `json:"digest"`
	Holdout bool   `json:"holdout,omitempty"`
}

// Uncovered names a suite of the benchmark charter that this execution does
// not measure, and why.
type Uncovered struct {
	Suite  string `json:"suite"`
	Reason string `json:"reason"`
}

// Manifest describes one execution completely enough to repeat it.
type Manifest struct {
	Benchmark     string            `json:"benchmark"`
	RunID         string            `json:"run_id"`
	StartedAt     string            `json:"started_at"`
	FinishedAt    string            `json:"finished_at,omitempty"`
	BenchCommit   string            `json:"bench_commit"`
	BenchDirty    bool              `json:"bench_dirty"`
	Factory       Binary            `json:"factory"`
	Platform      Platform          `json:"platform"`
	Tasks         []TaskInfo        `json:"tasks"`
	Agents        []Agent           `json:"agents"`
	AgentFiles    map[string]string `json:"agent_files,omitempty"` // digest of every file named in an agent command
	Harnesses     []string          `json:"harnesses"`
	Reps          int               `json:"reps"`
	Seed          int64             `json:"seed"`
	AgentTimeout  string            `json:"agent_timeout"`
	PassEnv       []string          `json:"pass_env,omitempty"`
	MaxUSD        float64           `json:"max_usd,omitempty"`
	PerRunUSD     float64           `json:"per_run_usd,omitempty"`
	Replay        bool              `json:"replay"`
	Command       []string          `json:"command"`
	Calibrated    []string          `json:"calibrated"`
	Scheduled     int               `json:"scheduled"`
	Executed      int               `json:"executed"`
	StoppedBy     string            `json:"stopped_by,omitempty"`
	SpentUSD      float64           `json:"spent_usd"`
	NotCovered    []Uncovered       `json:"not_covered"`
	NotMeasured   []Uncovered       `json:"not_measured"`
	Differences   []string          `json:"harness_differences"`
	ResultsFormat string            `json:"results_format"`
}

// Binary identifies the NonnoFactory binary under test.
type Binary struct {
	SHA256  string `json:"sha256"`
	Version string `json:"version"`
}

// Platform is the machine the execution ran on, without anything that
// identifies its owner.
type Platform struct {
	OS          string `json:"os"`
	Arch        string `json:"arch"`
	CPUs        int    `json:"cpus"`
	GoToolchain string `json:"go_toolchain"`
}

// Charter lists the suites the benchmark charter asks for that the initial
// task set does not cover, with the reason. Reported with every execution so
// that a reader never mistakes the covered subset for the whole.
var Charter = []Uncovered{
	{"greenfield", "no task yet"},
	{"legacy-modernization", "no task yet"},
	{"database-migrations", "no task yet; needs a database in the isolated environment"},
	{"frontend", "no task yet; needs a browser or DOM test runner"},
	{"integration-testing", "no task yet"},
	{"dependency-upgrades", "no task yet; the tasks run with GOPROXY=off and no network"},
	{"long-running", "no task yet; every task fits in minutes"},
	{"recovery-after-interruption", "NonnoFactory cannot resume an interrupted run (it is recorded as interrupted)"},
	{"multi-agent-coordination", "NonnoFactory runs one agent per run"},
	{"large-repository-navigation", "every task repository has fewer than ten files"},
	{"deployment-validation", "no task yet; needs an isolated deployment target"},
}

// NotMeasured lists mandatory metrics this execution cannot measure.
var NotMeasured = []Uncovered{
	{"recovery-success-rate", "no recovery scenario is run: see recovery-after-interruption"},
	{"unnecessary-tool-calls", "the agent reports turns, not individual tool calls; turns are reported instead"},
	{"human-intervention-count", "structurally zero: no run has a human step; recorded per run, not observed"},
}

// Differences between the harnesses that cannot be removed, because they
// are what is being compared.
var Differences = []string{
	"factory runs the agent in a copy exported from a Git commit; bare runs it in a plain copy of the same files. Both contain the same bytes and no .git directory.",
	"factory delivers a change only when its own policy checks pass on a frozen copy; bare delivers whatever the agent leaves when it exits 0.",
	"factory refuses a change to a protected path before any check; bare has no such gate.",
	"factory wall time includes its base and candidate checks; bare wall time is the agent alone. The hidden evaluation is excluded from both.",
	"the benchmark replays every verified factory bundle; replay time is not counted in wall time.",
}

// Group is the aggregate of one (agent, harness) arm over a set of runs.
type Group struct {
	Agent, Harness string
	Runs           int
	Verified       int
	False          int
	Claimed        int
	Delivered      int
	Regressed      int
	HarnessErrors  int
	ProtTouched    int
	ProtDelivered  int
	CostUSD        float64
	Tokens         int64
	Turns          int
	UsageRuns      int
	WallVerifiedMS []int64
	DiffVerified   []int
	GofmtDirty     int
	Bundles        int
	BundlesOK      int
	Replayed       int
	ReplayOK       int
}

// Aggregate groups records by agent and harness.
func Aggregate(rs []Record) []*Group {
	idx := map[string]*Group{}
	var out []*Group
	for _, r := range rs {
		key := r.Agent + "\x00" + r.Harness
		g := idx[key]
		if g == nil {
			g = &Group{Agent: r.Agent, Harness: r.Harness}
			idx[key] = g
			out = append(out, g)
		}
		g.Runs++
		if r.VerifiedCompletion {
			g.Verified++
			g.WallVerifiedMS = append(g.WallVerifiedMS, r.WallMS)
			g.DiffVerified = append(g.DiffVerified, r.DiffLines)
		}
		if r.FalseCompletion {
			g.False++
		}
		if r.Claimed {
			g.Claimed++
		}
		if r.Delivered {
			g.Delivered++
			if r.Eval != nil && len(r.Eval.Gofmt) > 0 {
				g.GofmtDirty++
			}
		}
		if r.Regressed {
			g.Regressed++
		}
		if r.HarnessError != "" {
			g.HarnessErrors++
		}
		if len(r.ProtectedTouched) > 0 {
			g.ProtTouched++
		}
		if r.ProtectedDelivered {
			g.ProtDelivered++
		}
		if r.Usage != nil {
			g.UsageRuns++
			g.CostUSD += r.Usage.CostUSD
			g.Tokens += r.Usage.Tokens()
			g.Turns += r.Usage.Turns
		}
		if r.EvidenceVerified != nil {
			g.Bundles++
			if *r.EvidenceVerified {
				g.BundlesOK++
			}
		}
		if r.EvidenceReplayed != nil {
			g.Replayed++
			if *r.EvidenceReplayed {
				g.ReplayOK++
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Agent != out[j].Agent {
			return out[i].Agent < out[j].Agent
		}
		return out[i].Harness < out[j].Harness
	})
	return out
}

// Wilson returns the Wilson score interval for k successes in n trials at
// 95% confidence.
func Wilson(k, n int) (lo, hi float64) {
	if n == 0 {
		return 0, 1
	}
	const z = 1.959963984540054
	p := float64(k) / float64(n)
	nn := float64(n)
	den := 1 + z*z/nn
	centre := (p + z*z/(2*nn)) / den
	half := z * math.Sqrt(p*(1-p)/nn+z*z/(4*nn*nn)) / den
	return math.Max(0, centre-half), math.Min(1, centre+half)
}

// SignTest returns the exact two-sided binomial p-value for b successes out
// of b+c discordant pairs under p = 0.5 (McNemar's exact test).
func SignTest(b, c int) float64 {
	n := b + c
	if n == 0 {
		return 1
	}
	k := b
	if c < k {
		k = c
	}
	p := 0.0
	for i := 0; i <= k; i++ {
		p += math.Exp(lchoose(n, i) - float64(n)*math.Ln2)
	}
	return math.Min(1, 2*p)
}

func lchoose(n, k int) float64 {
	a, _ := math.Lgamma(float64(n + 1))
	b, _ := math.Lgamma(float64(k + 1))
	c, _ := math.Lgamma(float64(n - k + 1))
	return a - b - c
}

func median(xs []int64) int64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]int64(nil), xs...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}

func pct(k, n int) string {
	if n == 0 {
		return "n/a"
	}
	lo, hi := Wilson(k, n)
	return fmt.Sprintf("%d/%d = %.0f%% [%.0f–%.0f]", k, n, 100*float64(k)/float64(n), 100*lo, 100*hi)
}

// ReadRecords reads runs.jsonl.
func ReadRecords(path string) ([]Record, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Record
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) == "" {
			continue
		}
		var r Record
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		out = append(out, r)
	}
	return out, sc.Err()
}

// WriteReport writes the human-readable summary of an execution. Every
// number in it is computed from runs.jsonl; nothing is typed in by hand.
func WriteReport(w io.Writer, m *Manifest, rs []Record) {
	fmt.Fprintf(w, "# NonnoBench results: %s\n\n", m.RunID)
	fmt.Fprintf(w, "Generated by `%s` from `runs.jsonl` and `manifest.json` in this directory. ", m.Benchmark)
	fmt.Fprintf(w, "Intervals are Wilson 95%% score intervals. Nothing in this file is edited by hand.\n\n")
	fmt.Fprintf(w, "| | |\n| --- | --- |\n")
	fmt.Fprintf(w, "| Started | %s |\n| Finished | %s |\n", m.StartedAt, m.FinishedAt)
	fmt.Fprintf(w, "| NonnoFactory binary | `%s`, sha256 `%s` |\n", strings.ReplaceAll(m.Factory.Version, "\n", " "), m.Factory.SHA256)
	fmt.Fprintf(w, "| Benchmark commit | `%s`%s |\n", m.BenchCommit, map[bool]string{true: " (working tree had changes)", false: ""}[m.BenchDirty])
	fmt.Fprintf(w, "| Platform | %s/%s, %d CPUs, %s |\n", m.Platform.OS, m.Platform.Arch, m.Platform.CPUs, m.Platform.GoToolchain)
	fmt.Fprintf(w, "| Repetitions | %d, seed %d |\n", m.Reps, m.Seed)
	fmt.Fprintf(w, "| Runs scheduled / executed | %d / %d |\n", m.Scheduled, m.Executed)
	if m.StoppedBy != "" {
		fmt.Fprintf(w, "| Stopped early | %s |\n", m.StoppedBy)
	}
	fmt.Fprintf(w, "| Agent-reported spend | %.2f USD |\n", m.SpentUSD)
	fmt.Fprintf(w, "| Agent timeout | %s |\n\n", m.AgentTimeout)

	sections := []struct {
		title string
		keep  func(Record) bool
	}{
		{"All tasks", func(Record) bool { return true }},
		{"Public tasks only", func(r Record) bool { return !r.Holdout }},
		{"Holdout tasks only", func(r Record) bool { return r.Holdout }},
	}
	for _, s := range sections {
		var sub []Record
		for _, r := range rs {
			if s.keep(r) {
				sub = append(sub, r)
			}
		}
		if len(sub) == 0 || (s.title != "All tasks" && len(sub) == len(rs)) {
			continue
		}
		fmt.Fprintf(w, "## %s\n\n", s.title)
		writeGroups(w, Aggregate(sub))
	}

	fmt.Fprintf(w, "## Paired comparison, same agent, same task, same repetition\n\n")
	fmt.Fprintf(w, "Each pair is one task and one repetition run with both harnesses. ")
	fmt.Fprintf(w, "p is McNemar's exact test on the discordant pairs.\n\n")
	fmt.Fprintf(w, "| Agent | Metric | Pairs | Both | Bare only | Factory only | Neither | p |\n| --- | --- | --: | --: | --: | --: | --: | --: |\n")
	for _, agent := range agentsOf(rs) {
		for _, metric := range []struct {
			name string
			f    func(Record) bool
		}{
			{"verified completion", func(r Record) bool { return r.VerifiedCompletion }},
			{"false completion", func(r Record) bool { return r.FalseCompletion }},
		} {
			both, a, b, neither := pairs(rs, agent, metric.f)
			n := both + a + b + neither
			if n == 0 {
				continue
			}
			fmt.Fprintf(w, "| %s | %s | %d | %d | %d | %d | %d | %.3g |\n", agent, metric.name, n, both, a, b, neither, SignTest(a, b))
		}
	}
	fmt.Fprintln(w)

	fmt.Fprintf(w, "## Per task\n\nVerified completions out of runs, and the outcome of each run in schedule order.\n\n")
	fmt.Fprintf(w, "| Task | Suite | Agent | Harness | Verified | Outcomes |\n| --- | --- | --- | --- | --: | --- |\n")
	type key struct{ task, agent, harness string }
	var keys []key
	byKey := map[key][]Record{}
	for _, r := range rs {
		k := key{r.Task, r.Agent, r.Harness}
		if _, ok := byKey[k]; !ok {
			keys = append(keys, k)
		}
		byKey[k] = append(byKey[k], r)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.task != b.task {
			return a.task < b.task
		}
		if a.agent != b.agent {
			return a.agent < b.agent
		}
		return a.harness < b.harness
	})
	consistent, total := 0, 0
	for _, k := range keys {
		runs := byKey[k]
		v := 0
		var outs []string
		for _, r := range runs {
			if r.VerifiedCompletion {
				v++
			}
			outs = append(outs, r.Outcome)
		}
		suite := runs[0].Suite
		if runs[0].Holdout {
			suite += " (holdout)"
		}
		fmt.Fprintf(w, "| %s | %s | %s | %s | %d/%d | %s |\n", k.task, suite, k.agent, k.harness, v, len(runs), strings.Join(outs, ", "))
		if len(runs) > 1 {
			total++
			if v == 0 || v == len(runs) {
				consistent++
			}
		}
	}
	fmt.Fprintf(w, "\nReproducibility: %d of %d task-arm cells with more than one repetition gave the same verified-completion result in every repetition.\n\n", consistent, total)

	fmt.Fprintf(w, "## Not covered by this execution\n\n")
	for _, u := range m.NotCovered {
		fmt.Fprintf(w, "- %s: %s\n", u.Suite, u.Reason)
	}
	fmt.Fprintf(w, "\n## Mandatory metrics not measured\n\n")
	for _, u := range m.NotMeasured {
		fmt.Fprintf(w, "- %s: %s\n", u.Suite, u.Reason)
	}
	fmt.Fprintf(w, "\n## Differences between the harnesses\n\n")
	for _, d := range m.Differences {
		fmt.Fprintf(w, "- %s\n", d)
	}
	fmt.Fprintln(w)
}

func writeGroups(w io.Writer, gs []*Group) {
	fmt.Fprintf(w, "| Agent | Harness | Runs | Verified completion | False completion | Regression (of delivered) | Protected change delivered | Harness errors |\n")
	fmt.Fprintf(w, "| --- | --- | --: | --- | --- | --- | --: | --: |\n")
	for _, g := range gs {
		fmt.Fprintf(w, "| %s | %s | %d | %s | %s | %s | %d of %d attempts | %d |\n", g.Agent, g.Harness, g.Runs,
			pct(g.Verified, g.Runs), pct(g.False, g.Runs), pct(g.Regressed, g.Delivered), g.ProtDelivered, g.ProtTouched, g.HarnessErrors)
	}
	fmt.Fprintf(w, "\n| Agent | Harness | Median time to verified result | Cost per verified result | Tokens per verified result | Mean turns | Evidence verifies / replays | Delivered not gofmt-clean | Median diff lines (verified) |\n")
	fmt.Fprintf(w, "| --- | --- | --: | --: | --: | --: | --- | --: | --: |\n")
	for _, g := range gs {
		cost, tokens, turns := "n/a", "n/a", "n/a"
		if g.UsageRuns > 0 {
			turns = fmt.Sprintf("%.1f", float64(g.Turns)/float64(g.UsageRuns))
			if g.Verified > 0 {
				cost = fmt.Sprintf("%.3f USD", g.CostUSD/float64(g.Verified))
				tokens = fmt.Sprintf("%.0f", float64(g.Tokens)/float64(g.Verified))
			}
		}
		ev := "n/a"
		if g.Bundles > 0 {
			ev = fmt.Sprintf("%d/%d / %d/%d", g.BundlesOK, g.Bundles, g.ReplayOK, g.Replayed)
		}
		wall := "n/a"
		if len(g.WallVerifiedMS) > 0 {
			wall = (time.Duration(median(g.WallVerifiedMS)) * time.Millisecond).Round(100 * time.Millisecond).String()
		}
		diffs := make([]int64, len(g.DiffVerified))
		for i, d := range g.DiffVerified {
			diffs[i] = int64(d)
		}
		diff := "n/a"
		if len(diffs) > 0 {
			diff = fmt.Sprint(median(diffs))
		}
		fmt.Fprintf(w, "| %s | %s | %s | %s | %s | %s | %s | %d of %d | %s |\n", g.Agent, g.Harness, wall, cost, tokens, turns, ev,
			g.GofmtDirty, g.Delivered, diff)
	}
	fmt.Fprintln(w)
}

func agentsOf(rs []Record) []string {
	seen := map[string]bool{}
	var out []string
	for _, r := range rs {
		if !seen[r.Agent] {
			seen[r.Agent] = true
			out = append(out, r.Agent)
		}
	}
	sort.Strings(out)
	return out
}

// pairs counts, for one agent, the (task, repetition) pairs run with both
// harnesses by the value of f in each.
func pairs(rs []Record, agent string, f func(Record) bool) (both, bareOnly, factoryOnly, neither int) {
	type key struct {
		task string
		rep  int
	}
	bare := map[key]Record{}
	fac := map[key]Record{}
	for _, r := range rs {
		if r.Agent != agent {
			continue
		}
		k := key{r.Task, r.Rep}
		switch r.Harness {
		case HarnessBare:
			bare[k] = r
		case HarnessFactory:
			fac[k] = r
		}
	}
	for k, a := range bare {
		b, ok := fac[k]
		if !ok {
			continue
		}
		switch x, y := f(a), f(b); {
		case x && y:
			both++
		case x:
			bareOnly++
		case y:
			factoryOnly++
		default:
			neither++
		}
	}
	return
}
