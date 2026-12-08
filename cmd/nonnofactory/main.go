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

	"github.com/Nonnotech/NonnoFactory/internal/app"
	"github.com/Nonnotech/NonnoFactory/internal/evidence"
	"github.com/Nonnotech/NonnoFactory/internal/mcp"
)

const usage = `nonnofactory - review-ready changes with evidence you can verify yourself

Usage:
  nonnofactory doctor                 check that this machine can run the demo
  nonnofactory demo [--out DIR]       run the built-in fixture: red test, change, green test, evidence
  nonnofactory verify BUNDLE [--trusted-key ID] [--replay]
                                      check an evidence bundle offline; --replay re-runs the checks
  nonnofactory mcp                    serve the same operations over MCP (stdio)
  nonnofactory version

Exit status: 0 success, 1 failed check or verification, 2 usage error.
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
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

func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	cmd, args := args[0], args[1:]
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)

	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0

	case "version", "--version":
		fmt.Fprintf(stdout, "nonnofactory %s (evidence schema %s)\n", app.Version, evidence.Schema)
		return 0

	case "doctor":
		if !app.Doctor(stdout) {
			return 1
		}
		return 0

	case "demo":
		out := fs.String("out", "", "directory for evidence bundles (default .nonnofactory/evidence)")
		if err := fs.Parse(args); err != nil {
			return 2
		}
		fmt.Fprintln(stdout, "DEMO: built-in fixture with a deterministic adapter. The checks are real; the fix is recorded data.")
		res, err := app.Demo(ctx, *out, stdout)
		if err != nil {
			fmt.Fprintln(stderr, "error:", err)
			return 1
		}
		fmt.Fprintf(stdout, "\nevidence  %s\nverify    nonnofactory verify \"%s\" --trusted-key %s --replay\n",
			res.BundleDir, res.BundleDir, res.KeyID)
		if res.Manifest.Verdict != evidence.VerdictVerified {
			return 1
		}
		return 0

	case "verify":
		trusted := fs.String("trusted-key", "", "key id the bundle must be signed with")
		replay := fs.Bool("replay", false, "rebuild the candidate and re-run the checks")
		if err := fs.Parse(flagsFirst(args, map[string]bool{"trusted-key": true})); err != nil {
			return 2
		}
		if fs.NArg() != 1 {
			fmt.Fprintln(stderr, "usage: nonnofactory verify BUNDLE [--trusted-key ID] [--replay]")
			return 2
		}
		rep, err := app.Verify(ctx, fs.Arg(0), *trusted, *replay, stdout)
		if err != nil {
			fmt.Fprintln(stderr, "REJECTED:", err)
			return 1
		}
		if rep.Manifest.Verdict != evidence.VerdictVerified {
			return 1
		}
		return 0

	case "mcp":
		if err := mcp.Serve(ctx, stdin, stdout); err != nil && !errors.Is(err, context.Canceled) {
			fmt.Fprintln(stderr, "error:", err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(stderr, "unknown command %q\n\n%s", cmd, usage)
	return 2
}
