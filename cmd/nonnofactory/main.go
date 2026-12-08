// Command nonnofactory turns a task into a review-ready change with evidence
// that can be verified independently.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/Nonnotech/NonnoFactory/internal/app"
	"github.com/Nonnotech/NonnoFactory/internal/evidence"
	"github.com/Nonnotech/NonnoFactory/internal/factory"
	"github.com/Nonnotech/NonnoFactory/internal/mcp"
)

const usage = `nonnofactory - review-ready changes with evidence you can verify yourself

Usage:
  nonnofactory doctor
      Check that this machine can run the demo.

  nonnofactory demo [--out DIR] [--isolation process|container]
      Run the built-in fixture: red test, change, green test, evidence.

  nonnofactory demo-repo DIR
      Create the demo fixture as a small Git repository with a failing test,
      a task and a policy, ready for "run" with a real agent.

  nonnofactory attest --base REV --candidate REV [--repo DIR] [--policy FILE]
                      [--title TEXT] [--out DIR] [--isolation process|container]
      Produce evidence about a commit in your repository: run the policy
      checks on the base and on the candidate and hold the difference to the
      policy scope. Policy comes from --policy, or from nonnofactory.json as
      of the base commit. It is never read from the candidate.

  nonnofactory run (--task TEXT | --task-file FILE) [--base REV] [--repo DIR] [--policy FILE]
                   [--pass-env NAME,...] [--agent-timeout 30m] [--out DIR]
                   [--isolation process|container] -- COMMAND [ARG...]
      Let COMMAND, typically a coding agent, change a copy of the base commit,
      then judge the result like attest does. The task is given to the
      command in NONNOFACTORY_TASK and in the file NONNOFACTORY_TASK_FILE.
      The command sees only a minimal environment plus the variables named
      by --pass-env. Your working tree is not touched.

  nonnofactory apply BUNDLE [--repo DIR] [--branch NAME] [--trusted-key ID]
                     [--policy FILE]
      Put the verified candidate of a bundle on a new branch, as one commit
      on top of the base commit. The bundle must have been produced under
      this repository's policy. Your working tree is not touched.

  nonnofactory verify BUNDLE [--trusted-key ID] [--require-isolation KIND]
                      [--replay [--repo DIR] [--base REV] [--policy FILE]
                                [--isolation KIND]]
      Check an evidence bundle offline. --replay rebuilds the candidate from
      your own trusted copy and re-runs the checks on the base and on the
      candidate. Replay executes code, so it needs either --trusted-key or,
      for a repository, --base naming the base revision you trust.

  nonnofactory inspect BUNDLE
      Print the statement of a bundle. Verifies nothing.

  nonnofactory runs
      List recorded runs and their status, including interrupted ones.

  nonnofactory key
      Print the id of this machine's signing key, to be pinned by verifiers.

  nonnofactory mcp
      Serve doctor, demo and verify over MCP (stdio).

  nonnofactory evolve run|log|approve|rollback
      Measure whether a change to the tool itself is an improvement, and
      keep the record. See "nonnofactory evolve".

  nonnofactory version

Exit status: 0 success, 1 failed check or verification, 2 usage error.
`

func main() {
	// Interrupt and termination both cancel the run, which kills the worker
	// or check in progress and records the run as cancelled. Once cancelled,
	// the handler is removed, so a second signal ends the process at once.
	ctx, stop := signal.NotifyContext(context.Background(), stopSignals...)
	go func() {
		<-ctx.Done()
		stop()
	}()
	os.Exit(run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// flagsFirst moves flags in front of positional arguments so that
// "verify BUNDLE --replay" works with the standard flag package.
func flagsFirst(args []string, takesValue map[string]bool) []string {
	var flags, rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") || a == "-" {
			rest = append(rest, a)
			continue
		}
		flags = append(flags, a)
		name := strings.TrimLeft(a, "-")
		if takesValue[name] && !strings.Contains(a, "=") && i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	return append(flags, rest...)
}

func report(stdout io.Writer, res *factory.Result, extra string) int {
	fmt.Fprintf(stdout, "\nevidence  %s\nverify    nonnofactory verify \"%s\" --trusted-key %s --replay%s\n",
		res.BundleDir, res.BundleDir, res.KeyID, extra)
	if res.Manifest.Verdict != evidence.VerdictVerified {
		return 1
	}
	return 0
}

func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	cmd, args := args[0], args[1:]
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fail := func(err error) int {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}

	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0

	case "version", "--version":
		fmt.Fprintf(stdout, "nonnofactory %s\nevidence predicate %s\n", app.Version, evidence.PredicateType)
		return 0

	case "doctor":
		if !app.Doctor(ctx, stdout) {
			return 1
		}
		return 0

	case "runs":
		if err := app.Runs(stdout); err != nil {
			return fail(err)
		}
		return 0

	case "key":
		id, err := app.KeyID()
		if err != nil {
			return fail(err)
		}
		fmt.Fprintln(stdout, id)
		return 0

	case "demo":
		out := fs.String("out", "", "directory for evidence bundles (default .nonnofactory/evidence)")
		iso := fs.String("isolation", "process", "process or container")
		if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
			return 2
		}
		fmt.Fprintln(stdout, "DEMO: built-in fixture with a deterministic adapter. The checks are real; the fix is recorded data.")
		res, err := app.Demo(ctx, *out, *iso, stdout)
		if err != nil {
			return fail(err)
		}
		return report(stdout, res, "")

	case "demo-repo":
		if len(args) != 1 {
			fmt.Fprintln(stderr, "usage: nonnofactory demo-repo DIR")
			return 2
		}
		if err := app.DemoRepo(ctx, args[0], stdout); err != nil {
			return fail(err)
		}
		return 0

	case "attest":
		var r app.AttestRequest
		fs.StringVar(&r.Repo, "repo", ".", "path of the local Git repository")
		fs.StringVar(&r.Base, "base", "", "revision of the reviewed base (required)")
		fs.StringVar(&r.Candidate, "candidate", "", "revision of the change under review (required)")
		fs.StringVar(&r.PolicyFile, "policy", "", "trusted policy file (default: nonnofactory.json as of the base commit)")
		fs.StringVar(&r.Title, "title", "", "task title (default: subject of the candidate commit)")
		fs.StringVar(&r.OutDir, "out", "", "directory for evidence bundles (default .nonnofactory/evidence)")
		fs.StringVar(&r.Isolation, "isolation", "process", "process or container")
		if err := fs.Parse(args); err != nil {
			return 2
		}
		if fs.NArg() != 0 || r.Base == "" || r.Candidate == "" {
			fmt.Fprintln(stderr, "usage: nonnofactory attest --base REV --candidate REV [--repo DIR] [--policy FILE]")
			return 2
		}
		res, err := app.Attest(ctx, r, stdout)
		if err != nil {
			return fail(err)
		}
		extra := " --repo \"" + r.Repo + "\""
		if r.PolicyFile != "" {
			extra += " --policy \"" + r.PolicyFile + "\""
		}
		return report(stdout, res, extra)

	case "run":
		var r app.RunRequest
		var passEnv, taskFile string
		fs.StringVar(&r.Repo, "repo", ".", "path of the local Git repository")
		fs.StringVar(&r.Base, "base", "HEAD", "revision the agent starts from")
		fs.StringVar(&r.PolicyFile, "policy", "", "trusted policy file (default: nonnofactory.json as of the base commit)")
		fs.StringVar(&r.Task, "task", "", "what the agent is asked to do")
		fs.StringVar(&taskFile, "task-file", "", "read the task from this file instead of --task")
		fs.StringVar(&passEnv, "pass-env", "", "comma-separated host variables the agent may see, e.g. an API key")
		fs.DurationVar(&r.AgentTimeout, "agent-timeout", 30*time.Minute, "how long the agent may run")
		fs.StringVar(&r.OutDir, "out", "", "directory for evidence bundles (default .nonnofactory/evidence)")
		fs.StringVar(&r.Isolation, "isolation", "process", "isolation of the checks: process or container")
		if err := fs.Parse(args); err != nil {
			return 2
		}
		if taskFile != "" {
			b, err := os.ReadFile(taskFile)
			if err != nil {
				return fail(err)
			}
			r.Task = string(b)
		}
		r.Agent = fs.Args()
		if len(r.Agent) == 0 || strings.TrimSpace(r.Task) == "" {
			fmt.Fprintln(stderr, "usage: nonnofactory run --task TEXT [--base REV] -- COMMAND [ARG...]")
			return 2
		}
		for _, name := range strings.Split(passEnv, ",") {
			if name = strings.TrimSpace(name); name != "" {
				r.PassEnv = append(r.PassEnv, name)
			}
		}
		res, err := app.Run(ctx, r, stdout)
		if err != nil {
			return fail(err)
		}
		extra := " --repo \"" + r.Repo + "\""
		if r.PolicyFile != "" {
			extra += " --policy \"" + r.PolicyFile + "\""
		}
		code := report(stdout, res, extra)
		if code == 0 {
			fmt.Fprintf(stdout, "apply     nonnofactory apply \"%s\" --repo \"%s\"\n", res.BundleDir, r.Repo)
		}
		return code

	case "apply":
		repo := fs.String("repo", ".", "path of the local Git repository")
		branch := fs.String("branch", "", "name of the new branch (default nonnofactory/<run id>)")
		trusted := fs.String("trusted-key", "", "key id the bundle must be signed with")
		policyFile := fs.String("policy", "", "the trusted policy file, if the run used one")
		if err := fs.Parse(flagsFirst(args, map[string]bool{"repo": true, "branch": true, "trusted-key": true, "policy": true})); err != nil {
			return 2
		}
		if fs.NArg() != 1 {
			fmt.Fprintln(stderr, "usage: nonnofactory apply BUNDLE [--repo DIR] [--branch NAME] [--trusted-key ID]")
			return 2
		}
		if _, err := app.Apply(ctx, fs.Arg(0), *trusted, *repo, *branch, *policyFile, stdout); err != nil {
			return fail(err)
		}
		return 0

	case "verify":
		var r app.VerifyRequest
		fs.StringVar(&r.TrustedKey, "trusted-key", "", "key id the bundle must be signed with")
		fs.StringVar(&r.RequireIsolation, "require-isolation", "", "reject evidence whose checks ran with another isolation")
		fs.BoolVar(&r.Replay, "replay", false, "rebuild the candidate and re-run the checks")
		fs.StringVar(&r.Repo, "repo", "", "with --replay: your clone of the repository")
		fs.StringVar(&r.PolicyFile, "policy", "", "with --replay: the trusted policy file, if one was used")
		fs.StringVar(&r.Base, "base", "", "with --replay and no --trusted-key: the base revision you trust")
		fs.StringVar(&r.Isolation, "isolation", "process", "with --replay: process or container")
		values := map[string]bool{"trusted-key": true, "require-isolation": true, "repo": true, "policy": true, "isolation": true, "base": true}
		if err := fs.Parse(flagsFirst(args, values)); err != nil {
			return 2
		}
		if fs.NArg() != 1 {
			fmt.Fprintln(stderr, "usage: nonnofactory verify BUNDLE [--trusted-key ID] [--replay]")
			return 2
		}
		r.Bundle = fs.Arg(0)
		if !r.Replay && (r.Repo != "" || r.PolicyFile != "" || r.Base != "") {
			fmt.Fprintln(stderr, "--repo, --policy and --base only apply with --replay")
			return 2
		}
		rep, err := app.Verify(ctx, r, stdout)
		if err != nil {
			fmt.Fprintln(stderr, "REJECTED:", err)
			return 1
		}
		if rep.Manifest.Verdict != evidence.VerdictVerified {
			return 1
		}
		return 0

	case "inspect":
		if len(args) != 1 {
			fmt.Fprintln(stderr, "usage: nonnofactory inspect BUNDLE")
			return 2
		}
		b, err := evidence.Inspect(args[0])
		if err != nil {
			return fail(err)
		}
		fmt.Fprintln(stderr, "UNVERIFIED: this prints the statement without checking it. Use `verify`.")
		stdout.Write(b)
		return 0

	case "evolve":
		return runEvolve(ctx, args, stdin, stdout, stderr)

	case "mcp":
		if err := mcp.Serve(ctx, stdin, stdout); err != nil && !errors.Is(err, context.Canceled) {
			return fail(err)
		}
		return 0
	}
	fmt.Fprintf(stderr, "unknown command %q\n\n%s", cmd, usage)
	return 2
}
