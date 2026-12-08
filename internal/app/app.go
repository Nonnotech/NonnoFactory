// Package app holds the operations shared by the CLI and the MCP server, so
// that both expose the same behaviour.
package app

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/Nonnotech/NonnoFactory/internal/evidence"
	"github.com/Nonnotech/NonnoFactory/internal/factory"
	"github.com/Nonnotech/NonnoFactory/internal/fixture"
	"github.com/Nonnotech/NonnoFactory/internal/gitsrc"
	"github.com/Nonnotech/NonnoFactory/internal/redact"
	"github.com/Nonnotech/NonnoFactory/internal/runlog"
	"github.com/Nonnotech/NonnoFactory/internal/workspace"
)

// buildVersion is set at build time with
// -ldflags "-X github.com/Nonnotech/NonnoFactory/internal/app.buildVersion=1.2.3".
// It must stay without an initialiser: the linker cannot set a variable
// that the program itself assigns at start.
var buildVersion string

// Version is the version of this binary: the one given at build time,
// otherwise the module version recorded by `go install …@version`.
var Version = resolveVersion()

func resolveVersion() string {
	if buildVersion != "" {
		return strings.TrimPrefix(buildVersion, "v")
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return "0.0.1-dev"
}

// DemoFixture is the fixture used by the demo.
const DemoFixture = "slugify"

// StateDir returns the directory for local state such as the signing key.
// NONNOFACTORY_HOME overrides the per-user default.
func StateDir() (string, error) {
	if d := os.Getenv("NONNOFACTORY_HOME"); d != "" {
		return d, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "nonnofactory"), nil
}

func signingKey() (ed25519.PrivateKey, error) {
	dir, err := StateDir()
	if err != nil {
		return nil, err
	}
	return evidence.LoadOrCreateKey(filepath.Join(dir, "keys", "signing.key"))
}

// SigningKey returns this machine's signing key, creating it on first use.
func SigningKey() (ed25519.PrivateKey, error) { return signingKey() }

// KeyID returns the id of this machine's signing key, creating the key on
// first use. It is what another party pins with --trusted-key.
func KeyID() (string, error) {
	key, err := signingKey()
	if err != nil {
		return "", err
	}
	return evidence.KeyID(key.Public().(ed25519.PublicKey)), nil
}

// Doctor checks the environment and reports whether the demo can run.
func Doctor(ctx context.Context, w io.Writer) bool {
	ok := true
	line := func(good, required bool, name, detail string) {
		mark := "ok  "
		if !good {
			mark = "warn"
			if required {
				mark = "FAIL"
				ok = false
			}
		}
		fmt.Fprintf(w, "[%s] %-14s %s\n", mark, name, detail)
	}
	line(true, true, "nonnofactory", fmt.Sprintf("%s %s/%s", Version, runtime.GOOS, runtime.GOARCH))

	if path, err := exec.LookPath("go"); err != nil {
		line(false, true, "go toolchain", "not found on PATH; the demo fixture runs `go test` (https://go.dev/dl/)")
	} else if out, err := exec.CommandContext(ctx, path, "version").Output(); err != nil {
		line(false, true, "go toolchain", "found but `go version` failed: "+err.Error())
	} else {
		line(true, true, "go toolchain", strings.TrimSpace(string(out)))
	}

	if _, err := exec.LookPath("git"); err != nil {
		line(false, false, "git", "not found; needed for everything that works on a repository, not for the demo")
	} else {
		line(true, false, "git", "found")
	}

	if path, err := exec.LookPath("docker"); err != nil {
		line(false, false, "docker", "not found; container isolation is unavailable")
	} else if out, err := exec.CommandContext(ctx, path, "version", "--format", "{{.Server.Version}}").Output(); err != nil {
		line(false, false, "docker", "found but the daemon does not answer; container isolation is unavailable")
	} else {
		line(true, false, "docker", "server "+strings.TrimSpace(string(out))+"; container isolation is available")
	}

	if dir, err := os.MkdirTemp("", "nonnofactory-doctor-"); err != nil {
		line(false, true, "temp dir", err.Error())
	} else {
		fx, _ := fixture.Get(DemoFixture)
		tree := ""
		if err := fx.Materialize(dir); err == nil {
			tree, _ = workspace.Digest(dir)
		}
		os.RemoveAll(dir)
		line(tree == fx.BaseTree, true, "fixture pin", fmt.Sprintf("%s %s (written to and read from the temp dir)", DemoFixture, tree))
	}

	if id, err := KeyID(); err != nil {
		line(false, true, "signing key", err.Error())
	} else {
		line(true, true, "signing key", id)
	}
	return ok
}

func common(outDir, isolation string, w io.Writer) (factory.Common, error) {
	key, err := signingKey()
	if err != nil {
		return factory.Common{}, err
	}
	if outDir == "" {
		outDir = filepath.Join(".nonnofactory", "evidence")
	}
	if outDir, err = filepath.Abs(outDir); err != nil {
		return factory.Common{}, err
	}
	journal, err := Journal()
	if err != nil {
		return factory.Common{}, err
	}
	return factory.Common{OutDir: outDir, Key: key, Version: Version, Log: w, Isolation: isolation, Journal: journal}, nil
}

// Journal returns the durable record of runs on this machine.
func Journal() (*runlog.Journal, error) {
	dir, err := StateDir()
	if err != nil {
		return nil, err
	}
	return runlog.Open(filepath.Join(dir, "runs")), nil
}

// Runs prints every recorded run, newest first.
func Runs(w io.Writer) error {
	j, err := Journal()
	if err != nil {
		return err
	}
	recs, bad, err := j.List(time.Now())
	if err != nil {
		return err
	}
	for _, b := range bad {
		fmt.Fprintf(w, "unreadable record skipped: %s\n", redact.Printable(b))
	}
	if len(recs) == 0 {
		fmt.Fprintln(w, "no runs recorded")
		return nil
	}
	for _, r := range recs {
		detail := r.Bundle
		if r.Error != "" {
			detail = r.Error
		}
		fmt.Fprintf(w, "%-24s %-7s %-11s %s\n", r.RunID, r.Kind, r.Status, redact.Printable(r.Task))
		if detail != "" {
			fmt.Fprintf(w, "%-24s %s\n", "", redact.Printable(detail))
		}
	}
	return nil
}

// Demo runs the fixture flow and writes a bundle under outDir.
func Demo(ctx context.Context, outDir, isolation string, w io.Writer) (*factory.Result, error) {
	fx, err := fixture.Get(DemoFixture)
	if err != nil {
		return nil, err
	}
	c, err := common(outDir, isolation, w)
	if err != nil {
		return nil, err
	}
	return factory.Run(ctx, factory.Options{Common: c, Fixture: fx})
}

// DemoRepo creates the demo fixture as a small Git repository in dir: the
// buggy code, a failing test, the task in ISSUE.md and a policy. The single
// commit is deterministic, so everyone gets the same commit id and evidence
// produced on it can be replayed by anyone.
func DemoRepo(ctx context.Context, dir string, w io.Writer) error {
	fx, err := fixture.Get(DemoFixture)
	if err != nil {
		return err
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return fmt.Errorf("%s exists and is not empty", dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := fx.MaterializeRepo(dir); err != nil {
		return err
	}
	commit, err := gitsrc.InitDeterministic(ctx, dir, "slugify demo: failing test and task")
	if err != nil {
		return err
	}
	if commit != fx.RepoCommit {
		return fmt.Errorf("the demo repository is %s, pinned as %s; your git may rewrite files on add", commit, fx.RepoCommit)
	}
	fmt.Fprintf(w, "repository %s\ncommit     %s\ntask       ISSUE.md\npolicy     %s\n\n", dir, commit, "nonnofactory.json")
	fmt.Fprintf(w, "Run an agent on it, for example:\n  cd %s\n  nonnofactory run --task-file ISSUE.md -- <your agent command>\n", dir)
	return nil
}

// AttestRequest names the two commits to compare and the trusted policy.
type AttestRequest struct {
	Repo, Base, Candidate, PolicyFile, Title, OutDir, Isolation string
}

// Attest runs the flow on two commits of a local repository.
func Attest(ctx context.Context, r AttestRequest, w io.Writer) (*factory.Result, error) {
	c, err := common(r.OutDir, r.Isolation, w)
	if err != nil {
		return nil, err
	}
	return factory.Attest(ctx, factory.AttestOptions{
		Common: c, Repo: r.Repo, Base: r.Base, Candidate: r.Candidate, PolicyFile: r.PolicyFile, Title: r.Title,
	})
}

// RunRequest describes a run in which a command produces the change.
type RunRequest struct {
	Repo, Base, PolicyFile, Task, OutDir, Isolation string
	Agent, PassEnv                                  []string
	AgentTimeout                                    time.Duration
}

// Run lets an agent command change a copy of the base commit and judges the
// result.
func Run(ctx context.Context, r RunRequest, w io.Writer) (*factory.Result, error) {
	c, err := common(r.OutDir, r.Isolation, w)
	if err != nil {
		return nil, err
	}
	return factory.RunAgent(ctx, factory.RunOptions{
		Common: c, Repo: r.Repo, Base: r.Base, PolicyFile: r.PolicyFile, Task: r.Task,
		Agent: r.Agent, PassEnv: r.PassEnv, AgentTimeout: r.AgentTimeout,
	})
}

// Apply verifies a bundle and puts its candidate on a new branch of repo.
func Apply(ctx context.Context, bundle, trustedKey, repo, branch, policyFile string, w io.Writer) (*factory.ApplyResult, error) {
	rep, err := evidence.Verify(bundle, evidence.Options{TrustedKey: trustedKey})
	if err != nil {
		return nil, err
	}
	if !rep.SignerPinned {
		fmt.Fprintf(w, "signer     NOT PINNED: %s proves integrity, not origin (use --trusted-key)\n", rep.KeyID)
	}
	res, err := factory.Apply(ctx, bundle, rep.Manifest, repo, branch, policyFile)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(w, "branch     %s\ncommit     %s\nparent     %s\ncandidate  %s (matches the evidence)\n",
		res.Branch, res.Commit, rep.Manifest.Source.GitCommit, rep.Manifest.Candidate.Tree)
	return res, nil
}

// VerifyRequest configures verification of a bundle.
type VerifyRequest struct {
	Bundle           string
	TrustedKey       string
	RequireIsolation string
	Replay           bool
	Repo             string // replay of a git source
	Base             string // replay of a git source without a pinned signer: the base you trust
	// KeyChosenByClient says TrustedKey was named by the party that also
	// supplied the bundle, as over MCP. Such a key checks the signature but
	// does not make the bundle's contents trusted for replay.
	KeyChosenByClient bool
	PolicyFile        string // replay of a git source attested with --policy
	Isolation         string // isolation for the replayed checks
}

// Verify checks a bundle offline and optionally replays its checks.
func Verify(ctx context.Context, r VerifyRequest, w io.Writer) (*evidence.Report, error) {
	rep, err := evidence.Verify(r.Bundle, evidence.Options{TrustedKey: r.TrustedKey, RequireIsolation: r.RequireIsolation})
	if err != nil {
		return nil, err
	}
	m := rep.Manifest
	fmt.Fprintf(w, "integrity  ok: signature, %d artifacts, policy, scope and check set\n", len(m.Artifacts))
	if rep.SignerPinned {
		fmt.Fprintf(w, "signer     trusted key %s\n", rep.KeyID)
	} else {
		fmt.Fprintf(w, "signer     NOT PINNED: %s proves integrity, not origin (use --trusted-key)\n", rep.KeyID)
	}
	fmt.Fprintf(w, "class      %s evidence, adapter %s, %s isolation\n", m.EvidenceClass, redact.Printable(m.Adapter.Name), m.Environment.Isolation)
	if m.Candidate.GitCommit != "" {
		fmt.Fprintf(w, "commit     %s (base %s)\n", m.Candidate.GitCommit, m.Source.GitCommit)
	}
	fmt.Fprintf(w, "candidate  %s\n", m.Candidate.Tree)
	if !m.RegressionProof {
		fmt.Fprintln(w, "note       the checks also passed on the base: this shows no regression, not a fix")
	}
	if r.Replay {
		fmt.Fprintln(w, "replay     rebuilding the candidate and re-running the base and candidate checks from local policy")
		err := factory.Replay(ctx, r.Bundle, m, factory.ReplayOptions{
			Common: factory.Common{Log: w, Isolation: r.Isolation}, Repo: r.Repo, PolicyFile: r.PolicyFile,
			SignerPinned: rep.SignerPinned && !r.KeyChosenByClient, Base: r.Base,
		})
		if err != nil {
			return nil, fmt.Errorf("replay: %w", err)
		}
		fmt.Fprintln(w, "replay     ok: same candidate tree, same result for every check")
	}
	fmt.Fprintf(w, "verdict    %s\n", m.Verdict)
	return rep, nil
}
