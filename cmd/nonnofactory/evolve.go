package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Nonnotech/NonnoFactory/internal/app"
	"github.com/Nonnotech/NonnoFactory/internal/evolve"
)

const evolveUsage = `nonnofactory evolve - measure whether a change to the tool itself is an improvement

  nonnofactory evolve run --baseline REV --candidate REV --hypothesis TEXT
                          [--gap ID] [--corpus-rev REV] [--holdout FILE]
                          [--repeat N] [--budget 30m] [--only ID,...]
                          [--repo DIR] [--ledger FILE]
      Build both revisions, run both through the same cases, and append the
      outcome to the ledger whatever it is. Cases and decision policy are
      read from --corpus-rev (default: the baseline), never from the
      candidate. Exit status 0 only when the decision is "eligible".

  nonnofactory evolve log [--ledger FILE]
      Verify the ledger and list every experiment, including rejected ones.

  nonnofactory evolve approve ID --approver NAME [--note TEXT]
                          [--accept-escalation] [--ledger FILE]
      Record a person's approval. Works only at a terminal: the experiment
      id must be typed to confirm.

  nonnofactory evolve rollback ID --by NAME --reason TEXT [--ledger FILE]
      Record that an approved promotion is withdrawn, and print the baseline
      revision to return to.
`

// interactive reports whether r is a terminal a person can type at.
func interactive(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func runEvolve(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, evolveUsage)
		return 2
	}
	sub, args := args[0], args[1:]
	fs := flag.NewFlagSet("evolve "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr)
	repo := fs.String("repo", ".", "path of the local Git repository")
	ledgerFlag := fs.String("ledger", "", "ledger file (default: evolution/ledger.jsonl in the repository)")
	fail := func(err error) int {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	ledger := func() string {
		if *ledgerFlag != "" {
			return *ledgerFlag
		}
		return filepath.Join(*repo, "evolution", "ledger.jsonl")
	}

	switch sub {
	case "run":
		var o evolve.Options
		var only string
		fs.StringVar(&o.Baseline, "baseline", "", "revision of the current tool (required)")
		fs.StringVar(&o.Candidate, "candidate", "", "revision of the proposed tool (required)")
		fs.StringVar(&o.CorpusRev, "corpus-rev", "", "revision the cases and policy are read from (default: the baseline)")
		fs.StringVar(&o.HoldoutFile, "holdout", "", "cases kept outside the repository")
		fs.StringVar(&o.Hypothesis, "hypothesis", "", "what is expected to improve (required)")
		fs.StringVar(&o.Gap, "gap", "", "id of the capability gap the candidate is meant to close")
		fs.IntVar(&o.Repeat, "repeat", 1, "executions of each case per revision")
		fs.DurationVar(&o.Budget, "budget", 30*time.Minute, "wall-clock limit for the whole experiment")
		fs.StringVar(&only, "only", "", "comma-separated case ids to run")
		if err := fs.Parse(args); err != nil {
			return 2
		}
		if fs.NArg() != 0 || o.Baseline == "" || o.Candidate == "" || strings.TrimSpace(o.Hypothesis) == "" {
			fmt.Fprint(stderr, evolveUsage)
			return 2
		}
		for _, id := range strings.Split(only, ",") {
			if id = strings.TrimSpace(id); id != "" {
				o.Only = append(o.Only, id)
			}
		}
		o.Repo, o.Version, o.Log = *repo, app.Version, stdout
		key, err := app.SigningKey()
		if err != nil {
			return fail(err)
		}
		// A damaged ledger is found before any time is spent.
		if _, err := evolve.ReadLedger(ledger()); err != nil {
			return fail(err)
		}
		rec, err := evolve.Run(ctx, o)
		if err != nil {
			return fail(err)
		}
		id, err := evolve.RecordExperiment(ledger(), rec, key)
		if err != nil {
			return fail(err)
		}
		printRecord(stdout, &evolve.State{Record: *rec})
		fmt.Fprintf(stdout, "recorded   %s in %s\n", id, ledger())
		if rec.Decision != evolve.DecisionEligible {
			return 1
		}
		fmt.Fprintf(stdout, "next       a person may approve it: nonnofactory evolve approve %s --approver NAME\n", id)
		return 0

	case "log":
		if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
			return 2
		}
		states, err := evolve.History(ledger())
		if err != nil {
			return fail(err)
		}
		if len(states) == 0 {
			fmt.Fprintln(stdout, "no experiments recorded")
			return 0
		}
		fmt.Fprintf(stdout, "ledger     ok: %s, chain and signatures verified\n\n", ledger())
		for _, st := range states {
			printRecord(stdout, st)
			fmt.Fprintln(stdout)
		}
		return 0

	case "approve":
		approver := fs.String("approver", "", "the person approving (required)")
		note := fs.String("note", "", "why")
		accept := fs.Bool("accept-escalation", false, "approve an escalated experiment; needs --note")
		values := map[string]bool{"approver": true, "note": true, "repo": true, "ledger": true}
		if err := fs.Parse(flagsFirst(args, values)); err != nil {
			return 2
		}
		if fs.NArg() != 1 || *approver == "" {
			fmt.Fprint(stderr, evolveUsage)
			return 2
		}
		id := fs.Arg(0)
		// Promotion is a person's decision. An agent, a script or a pipeline
		// has no terminal, and gets no further than this.
		if !interactive(stdin) {
			return fail(fmt.Errorf("approval is given by a person at a terminal; this session is not interactive"))
		}
		fmt.Fprintf(stdout, "Type %s to approve it as %s: ", id, *approver)
		typed, _ := bufio.NewReader(stdin).ReadString('\n')
		if strings.TrimSpace(typed) != id {
			return fail(fmt.Errorf("not confirmed; nothing was recorded"))
		}
		key, err := app.SigningKey()
		if err != nil {
			return fail(err)
		}
		if err := evolve.Approve(ledger(), id, *approver, *note, *accept, key); err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "approved   %s by %s\n", id, *approver)
		return 0

	case "rollback":
		by := fs.String("by", "", "who decided (required)")
		reason := fs.String("reason", "", "why (required)")
		values := map[string]bool{"by": true, "reason": true, "repo": true, "ledger": true}
		if err := fs.Parse(flagsFirst(args, values)); err != nil {
			return 2
		}
		if fs.NArg() != 1 || *by == "" || *reason == "" {
			fmt.Fprint(stderr, evolveUsage)
			return 2
		}
		key, err := app.SigningKey()
		if err != nil {
			return fail(err)
		}
		baseline, err := evolve.RollBack(ledger(), fs.Arg(0), *by, *reason, key)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "rolled back %s\nreturn to   %s (the baseline of that experiment)\n", fs.Arg(0), baseline)
		return 0
	}
	fmt.Fprint(stderr, evolveUsage)
	return 2
}

func printRecord(w io.Writer, st *evolve.State) {
	r := st.Record
	s := r.Summary
	status := r.Decision
	switch {
	case st.RolledBack != nil:
		status += ", approved by " + st.Approval.Approver + ", ROLLED BACK: " + st.RolledBack.Reason
	case st.Approval != nil:
		status += ", approved by " + st.Approval.Approver
	}
	if r.ID != "" {
		fmt.Fprintf(w, "%s  %s\n", r.ID, r.CreatedAt)
	}
	fmt.Fprintf(w, "hypothesis %s\n", r.Hypothesis)
	if r.Gap != "" {
		fmt.Fprintf(w, "gap        %s\n", r.Gap)
	}
	fmt.Fprintf(w, "baseline   %s\ncandidate  %s\n", r.Baseline, r.Candidate)
	fmt.Fprintf(w, "cases      %d: baseline passes %d, candidate passes %d; improved %d, regressed %d, flaky %d\n",
		s.Cases, s.BaselinePass, s.CandidatePass, s.Improved, s.Regressed, s.Flaky)
	if s.BaselineMS > 0 {
		fmt.Fprintf(w, "runtime    %d ms -> %d ms on the cases both pass (x%.2f), %d run(s) per case\n",
			s.BaselineMS, s.CandidateMS, float64(s.CandidateMS)/float64(s.BaselineMS), r.Repeat)
	}
	if r.HoldoutDigest == "" {
		fmt.Fprintln(w, "holdout    none: every case was visible to whoever wrote the candidate")
	} else {
		fmt.Fprintf(w, "holdout    %s\n", r.HoldoutDigest)
	}
	fmt.Fprintf(w, "decision   %s\n", status)
	for _, reason := range r.Reasons {
		fmt.Fprintf(w, "           - %s\n", reason)
	}
}
