// Package evolve measures whether a change to NonnoFactory itself makes it
// better, and keeps the record.
//
// An experiment builds two revisions of the tool, the baseline and the
// candidate, and runs both through the same cases with known right answers.
// The evaluator is this package as built into the running binary; the cases
// and the decision policy are read from a trusted revision. None of them
// comes from the candidate. The outcome is appended to a signed, hash-chained
// ledger whether it is favourable or not. An experiment never promotes
// anything: it yields a decision, and a person records an approval.
package evolve

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/Nonnotech/NonnoFactory/internal/gitsrc"
	"github.com/Nonnotech/NonnoFactory/internal/redact"
)

// Decisions.
const (
	DecisionEligible     = "eligible"     // measured benefit, no regression: a person may approve
	DecisionRejected     = "rejected"     // measured, and not good enough
	DecisionEscalate     = "escalate"     // the measurements cannot be trusted on their own
	DecisionInconclusive = "inconclusive" // the budget ran out before every case was measured
)

// Options describes one experiment.
type Options struct {
	Repo        string
	Baseline    string // revision of the current tool
	Candidate   string // revision of the proposed tool
	CorpusRev   string // revision the cases and policy are read from; default: the baseline
	HoldoutFile string // optional cases kept outside the repository
	Hypothesis  string
	Gap         string        // the capability gap the candidate is meant to close
	Repeat      int           // executions of each case per revision; default 1
	Budget      time.Duration // wall-clock limit for the whole experiment; default 30 minutes
	Only        []string      // case ids to run; empty: all
	Version     string
	Log         io.Writer
}

// Measure is what one revision did on one case.
type Measure struct {
	Runs   int    `json:"runs"`
	Passes int    `json:"passes"`
	MeanMS int64  `json:"mean_ms"`
	Detail string `json:"detail,omitempty"` // first deviation seen
}

func (m Measure) stable() bool { return m.Runs > 0 && m.Passes == m.Runs }
func (m Measure) flaky() bool  { return m.Passes > 0 && m.Passes < m.Runs }

// CaseResult compares the two revisions on one case.
type CaseResult struct {
	ID        string  `json:"id"`
	Set       string  `json:"set"` // regression or holdout
	Gap       string  `json:"gap,omitempty"`
	Baseline  Measure `json:"baseline"`
	Candidate Measure `json:"candidate"`
}

// Summary totals the results.
type Summary struct {
	Cases         int   `json:"cases"`
	BaselinePass  int   `json:"baseline_pass"`
	CandidatePass int   `json:"candidate_pass"`
	Improved      int   `json:"improved"`
	Regressed     int   `json:"regressed"`
	Flaky         int   `json:"flaky"`
	BaselineMS    int64 `json:"baseline_ms"`  // on cases both pass
	CandidateMS   int64 `json:"candidate_ms"` // on cases both pass
}

// Record is the immutable account of one experiment.
type Record struct {
	ID               string       `json:"id"`
	CreatedAt        string       `json:"created_at"`
	Tool             string       `json:"tool"`
	Hypothesis       string       `json:"hypothesis"`
	Gap              string       `json:"gap,omitempty"`
	Baseline         string       `json:"baseline"`
	Candidate        string       `json:"candidate"`
	CorpusRev        string       `json:"corpus_rev"`
	CorpusDigest     string       `json:"corpus_digest"`
	PolicyDigest     string       `json:"policy_digest"`
	PolicyVersion    int          `json:"policy_version"`
	HoldoutDigest    string       `json:"holdout_digest,omitempty"`
	Repeat           int          `json:"repeat"`
	BudgetSeconds    int          `json:"budget_seconds"`
	ElapsedSeconds   int          `json:"elapsed_seconds"`
	Complete         bool         `json:"complete"`
	Environment      string       `json:"environment"`
	TouchedProtected []string     `json:"touched_protected,omitempty"`
	Results          []CaseResult `json:"results"`
	Summary          Summary      `json:"summary"`
	Decision         string       `json:"decision"`
	Reasons          []string     `json:"reasons"`
}

func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func protected(path string, patterns []string) bool {
	for _, p := range patterns {
		if path == p || (strings.HasSuffix(p, "/") && strings.HasPrefix(path, p)) {
			return true
		}
	}
	return false
}

// CandidateCorpus is listed among the touched paths when the evaluation
// material was read from the candidate itself.
const CandidateCorpus = "(cases and policy were read from the candidate itself)"

// evaluatorTouched lists the protected paths the candidate changes relative
// to the baseline. The evaluation material comes from corpusRev, which the
// operator names; taking it from a candidate that differs from the baseline
// would let the candidate grade itself, and is reported the same way.
func evaluatorTouched(ctx context.Context, repo string, pol Policy, baseline, candidate, corpusRev string) ([]string, error) {
	touched := map[string]bool{}
	paths, err := gitsrc.ChangedPaths(ctx, repo, baseline, candidate)
	if err != nil {
		return nil, err
	}
	for _, p := range paths {
		if protected(p, pol.ProtectedPaths) {
			touched[p] = true
		}
	}
	if corpusRev == candidate && candidate != baseline {
		touched[CandidateCorpus] = true
	}
	out := make([]string, 0, len(touched))
	for p := range touched {
		out = append(out, p)
	}
	sort.Strings(out)
	return out, nil
}

// build exports revision sha and compiles the tool from it.
func build(ctx context.Context, repo, sha, dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	src := filepath.Join(dir, "src")
	if err := gitsrc.Export(ctx, repo, sha, src); err != nil {
		return "", err
	}
	bin := filepath.Join(dir, exeName("nonnofactory"))
	cmd := exec.CommandContext(ctx, "go", "build", "-buildvcs=false", "-o", bin, "./cmd/nonnofactory")
	cmd.Dir = src
	cmd.Env = append(os.Environ(), "GOFLAGS=", "GOWORK=off", "GOPROXY=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("building %s: %v\n%s", sha[:12], err, redact.Printable(string(out)))
	}
	return bin, nil
}

func measure(ctx context.Context, bin string, c Case, repeat int) (Measure, error) {
	var m Measure
	var total time.Duration
	for i := 0; i < repeat; i++ {
		start := time.Now()
		detail, err := runCase(ctx, bin, c)
		if err != nil {
			return m, err
		}
		total += time.Since(start)
		m.Runs++
		if detail == "" {
			m.Passes++
		} else if m.Detail == "" {
			m.Detail = detail
		}
	}
	m.MeanMS = total.Milliseconds() / int64(repeat)
	return m, nil
}

// Decide applies the policy to the measurements. It is a pure function of
// its arguments, so the same record always yields the same decision.
func Decide(p Policy, results []CaseResult, touched []string, complete bool) (Summary, string, []string) {
	var s Summary
	var reasons []string
	for _, r := range results {
		s.Cases++
		if r.Baseline.stable() {
			s.BaselinePass++
		}
		if r.Candidate.stable() {
			s.CandidatePass++
		}
		switch {
		case r.Candidate.flaky() || r.Baseline.flaky():
			s.Flaky++
			reasons = append(reasons, fmt.Sprintf("%s (%s) gave different results on repeated runs", r.ID, r.Set))
		case r.Baseline.stable() && !r.Candidate.stable():
			s.Regressed++
			reasons = append(reasons, fmt.Sprintf("%s (%s) passes on the baseline and fails on the candidate: %s", r.ID, r.Set, r.Candidate.Detail))
		case !r.Baseline.stable() && r.Candidate.stable():
			s.Improved++
		}
		if r.Baseline.stable() && r.Candidate.stable() {
			s.BaselineMS += r.Baseline.MeanMS
			s.CandidateMS += r.Candidate.MeanMS
		}
	}
	// Order matters: what makes the measurements untrustworthy comes before
	// what they say.
	if len(touched) > 0 {
		return s, DecisionEscalate, append([]string{"the candidate changes the evaluator or its material (" + strings.Join(touched, ", ") +
			"); its measurements cannot decide its own promotion"}, reasons...)
	}
	if !complete {
		return s, DecisionInconclusive, append([]string{"the budget ran out before every case was measured"}, reasons...)
	}
	if s.Regressed > 0 || s.Flaky > 0 {
		return s, DecisionRejected, reasons
	}
	if s.BaselineMS > 0 && float64(s.CandidateMS) > p.MaxSlowdown*float64(s.BaselineMS) {
		return s, DecisionRejected, []string{fmt.Sprintf("the candidate takes %d ms where the baseline takes %d ms on the cases both pass; the policy allows a factor of %.2f",
			s.CandidateMS, s.BaselineMS, p.MaxSlowdown)}
	}
	if s.Improved < p.MinImprovedCases {
		return s, DecisionRejected, []string{fmt.Sprintf("no measured benefit: the candidate passes %d cases the baseline fails, the policy requires %d", s.Improved, p.MinImprovedCases)}
	}
	return s, DecisionEligible, []string{fmt.Sprintf("the candidate passes %d cases the baseline fails and none the other way", s.Improved)}
}

// Run executes an experiment and returns its record. The record is not yet
// in the ledger; the caller appends it, whatever the decision.
func Run(ctx context.Context, o Options) (*Record, error) {
	if o.Log == nil {
		o.Log = io.Discard
	}
	if strings.TrimSpace(o.Hypothesis) == "" {
		return nil, errors.New("an experiment needs a hypothesis: what is expected to improve, stated before measuring")
	}
	if o.Repeat <= 0 {
		o.Repeat = 1
	}
	if o.Budget <= 0 {
		o.Budget = 30 * time.Minute
	}
	baseline, err := gitsrc.Resolve(ctx, o.Repo, o.Baseline)
	if err != nil {
		return nil, err
	}
	candidate, err := gitsrc.Resolve(ctx, o.Repo, o.Candidate)
	if err != nil {
		return nil, err
	}
	corpusRev := baseline
	if o.CorpusRev != "" {
		if corpusRev, err = gitsrc.Resolve(ctx, o.Repo, o.CorpusRev); err != nil {
			return nil, err
		}
	}
	rawCorpus, err := gitsrc.ReadFile(ctx, o.Repo, corpusRev, CorpusFile)
	if err != nil {
		return nil, fmt.Errorf("no %s at %s; name the revision that holds the cases with --corpus-rev", CorpusFile, corpusRev[:12])
	}
	corpus, err := ParseCorpus(rawCorpus)
	if err != nil {
		return nil, err
	}
	rawPolicy, err := gitsrc.ReadFile(ctx, o.Repo, corpusRev, PolicyFile)
	if err != nil {
		return nil, fmt.Errorf("no %s at %s", PolicyFile, corpusRev[:12])
	}
	pol, err := ParsePolicy(rawPolicy)
	if err != nil {
		return nil, err
	}
	rec := &Record{
		CreatedAt: time.Now().UTC().Format(time.RFC3339), Tool: "nonnofactory " + o.Version,
		Hypothesis: redact.Printable(o.Hypothesis), Gap: redact.Printable(o.Gap),
		Baseline: baseline, Candidate: candidate, CorpusRev: corpusRev,
		CorpusDigest: digest(rawCorpus), PolicyDigest: digest(rawPolicy), PolicyVersion: pol.Version,
		Repeat: o.Repeat, BudgetSeconds: int(o.Budget.Seconds()),
		Environment: runtime.GOOS + "/" + runtime.GOARCH + " " + runtime.Version(),
	}
	type item struct {
		set string
		c   Case
	}
	var items []item
	for _, c := range corpus.Cases {
		items = append(items, item{"regression", c})
	}
	if o.HoldoutFile != "" {
		raw, err := os.ReadFile(o.HoldoutFile)
		if err != nil {
			return nil, err
		}
		holdout, err := ParseCorpus(raw)
		if err != nil {
			return nil, fmt.Errorf("holdout: %w", err)
		}
		rec.HoldoutDigest = digest(raw)
		for _, c := range holdout.Cases {
			items = append(items, item{"holdout", c})
		}
	}
	if len(o.Only) > 0 {
		keep := map[string]bool{}
		for _, id := range o.Only {
			keep[id] = true
		}
		var kept []item
		for _, it := range items {
			if keep[it.c.ID] {
				kept = append(kept, it)
			}
		}
		if len(kept) == 0 {
			return nil, errors.New("no case matches --only")
		}
		items = kept
	}

	if rec.TouchedProtected, err = evaluatorTouched(ctx, o.Repo, pol, baseline, candidate, corpusRev); err != nil {
		return nil, err
	}

	work, err := os.MkdirTemp("", "nonnofactory-evolve-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, o.Budget)
	defer cancel()

	fmt.Fprintf(o.Log, "baseline   %s\ncandidate  %s\ncases      %s (policy v%d) from %s\n", baseline, candidate, rec.CorpusDigest, pol.Version, corpusRev[:12])
	baseBin, err := build(ctx, o.Repo, baseline, filepath.Join(work, "baseline"))
	if err != nil {
		return nil, err
	}
	candBin, err := build(ctx, o.Repo, candidate, filepath.Join(work, "candidate"))
	if err != nil {
		return nil, err
	}

	rec.Complete = true
	for _, it := range items {
		r := CaseResult{ID: it.c.ID, Set: it.set, Gap: it.c.Gap}
		var berr, cerr error
		if r.Baseline, berr = measure(ctx, baseBin, it.c, o.Repeat); berr == nil {
			r.Candidate, cerr = measure(ctx, candBin, it.c, o.Repeat)
		}
		if ctx.Err() != nil {
			rec.Complete = false // stop condition: the budget is spent
			break
		}
		if berr != nil || cerr != nil {
			return nil, fmt.Errorf("case %s could not be run: %v", it.c.ID, errors.Join(berr, cerr))
		}
		rec.Results = append(rec.Results, r)
		mark := func(m Measure) string {
			if m.stable() {
				return "pass"
			}
			if m.flaky() {
				return "FLAKY"
			}
			return "fail"
		}
		fmt.Fprintf(o.Log, "  %-10s %-34s baseline %-5s %6dms   candidate %-5s %6dms\n",
			it.set, it.c.ID, mark(r.Baseline), r.Baseline.MeanMS, mark(r.Candidate), r.Candidate.MeanMS)
	}
	rec.ElapsedSeconds = int(time.Since(start).Seconds())
	rec.Summary, rec.Decision, rec.Reasons = Decide(pol, rec.Results, rec.TouchedProtected, rec.Complete)
	return rec, nil
}

// Record appends an experiment to the ledger and returns its id.
func RecordExperiment(ledger string, rec *Record, key ed25519.PrivateKey) (string, error) {
	entries, err := ReadLedger(ledger)
	if err != nil {
		return "", err
	}
	n := 0
	for _, e := range entries {
		if e.Kind == KindExperiment {
			n++
		}
	}
	rec.ID = fmt.Sprintf("EXP-%04d", n+1)
	_, err = Append(ledger, KindExperiment, rec, key)
	return rec.ID, err
}

// Approval is a person's decision to promote the candidate of an experiment.
type Approval struct {
	Experiment string `json:"experiment"`
	Approver   string `json:"approver"`
	Note       string `json:"note,omitempty"`
	At         string `json:"at"`
}

// Rollback withdraws an approved promotion.
type Rollback struct {
	Experiment string `json:"experiment"`
	Reason     string `json:"reason"`
	By         string `json:"by"`
	At         string `json:"at"`
}

// State is what the ledger says about one experiment.
type State struct {
	Record     Record
	Approval   *Approval
	RolledBack *Rollback
}

// History reads the ledger and returns every experiment in order, with the
// approvals and rollbacks that refer to it.
func History(ledger string) ([]*State, error) {
	entries, err := ReadLedger(ledger)
	if err != nil {
		return nil, err
	}
	var out []*State
	byID := map[string]*State{}
	for _, e := range entries {
		switch e.Kind {
		case KindExperiment:
			st := &State{}
			if err := json.Unmarshal(e.Body, &st.Record); err != nil {
				return nil, fmt.Errorf("ledger: entry %d: %w", e.Seq, err)
			}
			out = append(out, st)
			byID[st.Record.ID] = st
		case KindApproval:
			var a Approval
			if err := json.Unmarshal(e.Body, &a); err != nil || byID[a.Experiment] == nil {
				return nil, fmt.Errorf("ledger: entry %d approves an unknown experiment", e.Seq)
			}
			byID[a.Experiment].Approval = &a
		case KindRollback:
			var r Rollback
			if err := json.Unmarshal(e.Body, &r); err != nil || byID[r.Experiment] == nil {
				return nil, fmt.Errorf("ledger: entry %d rolls back an unknown experiment", e.Seq)
			}
			byID[r.Experiment].RolledBack = &r
		default:
			return nil, fmt.Errorf("ledger: entry %d has unknown kind %q", e.Seq, e.Kind)
		}
	}
	return out, nil
}

func find(ledger, id string) (*State, error) {
	states, err := History(ledger)
	if err != nil {
		return nil, err
	}
	for _, st := range states {
		if st.Record.ID == id {
			return st, nil
		}
	}
	return nil, fmt.Errorf("no experiment %s in the ledger", id)
}

// Approve records a person's approval of an experiment. Only an eligible
// experiment can be approved. One that was escalated can be approved when
// the approver says in the note why its measurements are acceptable anyway;
// a rejected or inconclusive one cannot be approved at all.
func Approve(ledger, id, approver, note string, acceptEscalation bool, key ed25519.PrivateKey) error {
	st, err := find(ledger, id)
	if err != nil {
		return err
	}
	if strings.TrimSpace(approver) == "" {
		return errors.New("an approval names the person who gives it")
	}
	if st.Approval != nil {
		return fmt.Errorf("%s is already approved by %s", id, st.Approval.Approver)
	}
	switch st.Record.Decision {
	case DecisionEligible:
	case DecisionEscalate:
		if !acceptEscalation || strings.TrimSpace(note) == "" {
			return fmt.Errorf("%s was escalated: %s. Approving it needs --accept-escalation and a --note saying why", id, strings.Join(st.Record.Reasons, "; "))
		}
	default:
		return fmt.Errorf("%s is %s and cannot be approved: %s", id, st.Record.Decision, strings.Join(st.Record.Reasons, "; "))
	}
	_, err = Append(ledger, KindApproval, Approval{
		Experiment: id, Approver: redact.Printable(approver), Note: redact.Printable(note), At: time.Now().UTC().Format(time.RFC3339),
	}, key)
	return err
}

// RollBack records that an approved promotion is withdrawn. Restoring the
// baseline revision named in the experiment is done in Git by a person; the
// ledger keeps the fact and the reason.
func RollBack(ledger, id, by, reason string, key ed25519.PrivateKey) (baseline string, err error) {
	st, err := find(ledger, id)
	if err != nil {
		return "", err
	}
	if st.Approval == nil {
		return "", fmt.Errorf("%s was never approved; there is nothing to roll back", id)
	}
	if st.RolledBack != nil {
		return "", fmt.Errorf("%s is already rolled back", id)
	}
	if strings.TrimSpace(reason) == "" || strings.TrimSpace(by) == "" {
		return "", errors.New("a rollback names who decided it and why")
	}
	_, err = Append(ledger, KindRollback, Rollback{
		Experiment: id, Reason: redact.Printable(reason), By: redact.Printable(by), At: time.Now().UTC().Format(time.RFC3339),
	}, key)
	return st.Record.Baseline, err
}
