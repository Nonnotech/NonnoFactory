package factory

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Nonnotech/NonnoFactory/internal/adapter"
	"github.com/Nonnotech/NonnoFactory/internal/evidence"
	"github.com/Nonnotech/NonnoFactory/internal/gitsrc"
	"github.com/Nonnotech/NonnoFactory/internal/redact"
	"github.com/Nonnotech/NonnoFactory/internal/runner"
	"github.com/Nonnotech/NonnoFactory/internal/workspace"
)

// RunOptions configures a run in which a command, typically a coding agent,
// produces the change.
type RunOptions struct {
	Common
	Repo         string
	Base         string        // revision the agent starts from
	PolicyFile   string        // empty: nonnofactory.json as of the base commit
	Task         string        // what the agent is asked to do
	Agent        []string      // command to run in a copy of the base
	PassEnv      []string      // names of host variables the agent may see
	AgentTimeout time.Duration // default 30 minutes
}

// agentPassthrough is what an agent sees of the host environment besides the
// variables named by the operator: enough to start, nothing secret.
var agentPassthrough = []string{
	"PATH", "PATHEXT", "SystemRoot", "SystemDrive", "ComSpec", "TEMP", "TMP", "TMPDIR",
	"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "ProgramData", "ProgramFiles",
	"USER", "USERNAME", "LOGNAME", "SHELL", "LANG", "LC_ALL", "TERM",
	"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME",
}

// AgentPassthrough returns the names of the host variables an agent sees
// without being asked, so that a harness comparing NonnoFactory with an
// agent alone can give both the same environment.
func AgentPassthrough() []string { return append([]string(nil), agentPassthrough...) }

// commandAdapter runs an operator-chosen command in the worker copy. The
// command is untrusted: whatever it leaves behind is held to the policy
// scope and judged by checks it did not choose.
type commandAdapter struct {
	argv     []string
	passEnv  []string
	timeout  time.Duration
	task     string
	log      []byte
	secrets  []string
	duration time.Duration
}

func (a *commandAdapter) Info() adapter.Info {
	name := strings.TrimSuffix(filepath.Base(a.argv[0]), ".exe")
	return adapter.Info{Name: name, Kind: "command"}
}

func (a *commandAdapter) Report() workerReport {
	return workerReport{log: a.log, secrets: a.secrets, duration: a.duration}
}

func (a *commandAdapter) Propose(ctx context.Context, _ adapter.Task, dir string) error {
	// The task is handed over outside the tree, so it is never part of the change.
	side, err := os.MkdirTemp("", "nonnofactory-task-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(side)
	taskFile := filepath.Join(side, "task.md")
	if err := os.WriteFile(taskFile, []byte(a.task+"\n"), 0o600); err != nil {
		return err
	}
	var env []string
	allowed := append(append([]string{}, agentPassthrough...), a.passEnv...)
	for _, kv := range os.Environ() {
		name, value, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		for i, want := range allowed {
			if strings.EqualFold(name, want) {
				env = append(env, kv)
				if i >= len(agentPassthrough) {
					a.secrets = append(a.secrets, value)
				}
				break
			}
		}
	}
	env = append(env, "NONNOFACTORY_TASK="+a.task, "NONNOFACTORY_TASK_FILE="+taskFile)

	res, err := runner.Run(ctx, dir, a.argv, a.timeout, env)
	a.log, a.duration = res.Output, res.Duration
	if err != nil {
		return err
	}
	if res.TimedOut {
		return fmt.Errorf("the agent did not finish within %s", a.timeout)
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("the agent exited with status %d", res.ExitCode)
	}
	return nil
}

// RunAgent lets a command change a copy of the base commit, then judges the
// result exactly as Attest judges a commit: scope gate, frozen candidate,
// policy checks from the base, signed evidence.
func RunAgent(ctx context.Context, o RunOptions) (*Result, error) {
	if len(o.Agent) == 0 || o.Agent[0] == "" {
		return nil, errors.New("no agent command given")
	}
	if strings.TrimSpace(o.Task) == "" {
		return nil, errors.New("no task given")
	}
	baseSHA, err := gitsrc.Resolve(ctx, o.Repo, o.Base)
	if err != nil {
		return nil, err
	}
	pol, err := resolvePolicy(ctx, o.Repo, baseSHA, o.PolicyFile)
	if err != nil {
		return nil, err
	}
	timeout := o.AgentTimeout
	if timeout <= 0 {
		timeout = 30 * time.Minute
	}
	// The title is the first line of the task, without Markdown heading marks.
	title, _, _ := strings.Cut(strings.TrimSpace(o.Task), "\n")
	title = strings.TrimSpace(strings.TrimLeft(title, "# "))
	return run(ctx, job{
		Common:  o.Common,
		kind:    "run",
		task:    evidence.Task{ID: baseSHA[:12], Title: title},
		source:  evidence.Source{Kind: "git", GitCommit: baseSHA},
		policy:  pol,
		base:    func(dst string) error { return gitsrc.Export(ctx, o.Repo, baseSHA, dst) },
		adapter: &commandAdapter{argv: o.Agent, passEnv: o.PassEnv, timeout: timeout, task: o.Task},
	})
}

// ApplyResult names what Apply created.
type ApplyResult struct {
	Branch string
	Commit string
}

// Apply turns the candidate of a verified bundle into a commit on a new
// branch of repo, whose parent is the base commit named in the bundle. The
// working tree, index and HEAD are not touched. The new commit is exported
// and its tree digest compared with the evidence, so the branch is known to
// hold exactly the candidate that was judged.
//
// The path scope is the repository's own: the policy is resolved from the
// base commit (or policyFile) exactly as for a run, and the bundle must have
// been produced under that policy. A bundle cannot bring its own scope.
func Apply(ctx context.Context, bundleDir string, m *evidence.Manifest, repo, branch, policyFile string) (*ApplyResult, error) {
	if m.Verdict != evidence.VerdictVerified {
		return nil, errors.New("only a verified candidate can be applied")
	}
	if m.Source.Kind != "git" {
		return nil, fmt.Errorf("a %s source cannot be applied to a repository", m.Source.Kind)
	}
	pol, err := resolvePolicy(ctx, repo, m.Source.GitCommit, policyFile)
	if err != nil {
		return nil, err
	}
	if pol.Digest != m.Policy.Digest {
		return nil, errors.New("the bundle was produced under a policy other than this repository's policy at the base commit; nothing was created")
	}
	if branch == "" {
		branch = "nonnofactory/" + m.RunID
	}
	var changes []gitsrc.FileChange
	for _, c := range m.Candidate.Changes {
		if err := pol.PathAllowed(c.Path); err != nil {
			return nil, err
		}
		fc := gitsrc.FileChange{Path: c.Path, Deleted: c.Status == "deleted"}
		if !fc.Deleted {
			b, err := os.ReadFile(filepath.Join(bundleDir, "files", filepath.FromSlash(c.Path)))
			if err != nil {
				return nil, err
			}
			fc.Content = b
		}
		changes = append(changes, fc)
	}
	message := fmt.Sprintf("%s\n\nNonnoFactory-Run: %s\nNonnoFactory-Candidate: %s\n", redact.Printable(m.Task.Title), m.RunID, m.Candidate.Tree)
	commit, err := gitsrc.CommitChanges(ctx, repo, m.Source.GitCommit, changes, message)
	if err != nil {
		return nil, err
	}
	check, err := os.MkdirTemp("", "nonnofactory-apply-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(check)
	exported := filepath.Join(check, "tree")
	if err := gitsrc.Export(ctx, repo, commit, exported); err != nil {
		return nil, err
	}
	tree, err := workspace.Digest(exported)
	if err != nil {
		return nil, err
	}
	if tree != m.Candidate.Tree {
		return nil, fmt.Errorf("the commit would be %s, the evidence is about %s; nothing was created", tree, m.Candidate.Tree)
	}
	if err := gitsrc.CreateBranch(ctx, repo, branch, commit); err != nil {
		return nil, err
	}
	return &ApplyResult{Branch: branch, Commit: commit}, nil
}

// storedLog prepares captured output for a bundle: host paths and
// credentials are removed.
func storedLog(out []byte, secrets []string, paths ...[2]string) []byte {
	// Secrets first: a path placeholder inside a secret would hide it from the
	// literal match.
	return redactPaths(redact.Secrets(out, secrets...), paths...)
}
