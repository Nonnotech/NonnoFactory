# Architecture and contracts

Status legend: **[now]** implemented and tested in this repository,
**[F1]…[F4]** planned for that gate in the [roadmap](ROADMAP.md). If this
document and the code disagree, the code and its tests win; open an issue.

## One product flow

```mermaid
flowchart LR
    T[Task + exact base] --> S[Snapshot]
    S --> R[Base checks]
    S --> W[Worker<br/>untrusted]
    W --> G[Scope gate<br/>allowed / protected paths]
    G --> F[Frozen candidate<br/>tree digest]
    F --> V[Independent checks<br/>trusted policy]
    V --> E[Signed evidence<br/>in-toto + DSSE]
    E --> A[Approval bound to exact candidate]
    A --> P[Publisher<br/>Draft PR]
```

Three entry points use this flow today:

- `demo` — a built-in fixture and a recorded fix, to show the flow.
- `attest` — two commits of your own repository. The candidate commit is the
  proposal; it does not matter whether a person or an agent wrote it.
- `run` — a command, typically a coding agent, changes a private copy of the
  base commit; what it leaves behind is the proposal. `apply` then puts a
  verified candidate on a new branch and checks that the commit has exactly
  the candidate's tree digest.

## Trust boundaries

| Zone | Trusted? | Holds | Never holds |
| --- | --- | --- | --- |
| Policy | Yes | Command argv, timeouts, allowed and protected paths, image | Anything from the candidate, the task or a model |
| Orchestrator and run journal | Yes | Run state | Credentials in logs |
| Worker / candidate | **No** | A copy of one repository | Publish tokens. In process isolation it runs as the operator and can read the signing key; only a container keeps the key from it |
| Verifier | Yes, independent of the worker | A frozen copy of the candidate, trusted policy | The worker's workspace or its claims |
| Signer | Yes | Private signing key | — |
| Publisher [F3] | Yes | Scoped repo credentials | Ability to publish anything but the approved commit |
| Model gateway [F2] | Yes | Provider keys, budget caps | — |

Rules that follow, each enforced by tests:

- Repository content, task text, check output and model output are **data**.
  They cannot widen scope, add commands or grant rights.
- **Policy comes from the base, never from the candidate.** For a repository
  it is `nonnofactory.json` as of the base commit, or a file the operator
  names. A policy file in the repository is protected from the candidate
  automatically. See [POLICY.md](POLICY.md).
- A check result is attributed only to the tree digest it ran on.
- The verifier never executes a command taken from an evidence bundle.
- Revisions and commit ids are validated before they reach Git, so they
  cannot be read as options.

## Components

| Package | Responsibility | Status |
| --- | --- | --- |
| `cmd/nonnofactory` | CLI | now |
| `internal/app` | Operations shared by the CLI and the MCP server | now |
| `internal/factory` | The flow, `attest`, replay | now |
| `internal/evidence` | Bundle writer, DSSE signing, offline verifier | now |
| `internal/policy` | Policy file, digest, path scope rules | now |
| `internal/runner` | One trusted command as a host process or in a container | now |
| `internal/workspace` | Tree copy and canonical tree digest | now |
| `internal/gitsrc` | Exact commits out of a local repository | now |
| `internal/runlog` | Durable run journal with heartbeat | now |
| `internal/redact` | Credential redaction for stored output | now |
| `internal/fixture`, `internal/adapter` | Built-in fixture, adapter contract | now |
| `internal/mcp` | MCP stdio server | now |
| resumable attempts with leases and fencing | Continue an interrupted run | F1 |
| model gateway, confined agent | Budget and tool limits, agent in a container | F2 |
| control service, GitHub App, publisher | Team use | F3 |

## Isolation

| | Process (default) | Container |
| --- | --- | --- |
| File system | Fresh copy of the tree; host files still readable | Only the copy is mounted |
| Network | Available | None, unless policy allows it |
| Host environment | Allow-list; credentials dropped | Nothing passed in |
| Privileges | Those of the user | All capabilities dropped, no new privileges |
| On timeout | Whole process tree killed | Container killed |
| Needs | Nothing | Docker, image pinned by digest |

**Process isolation is not a sandbox.** It keeps evidence honest against a
careless worker; it does not contain hostile code. Use container isolation
for code you do not trust, and require it when verifying
(`--require-isolation container`). The isolation used is recorded in the
evidence. Per-check resource limits and egress policy are planned [F4].

Check logs are redacted before they are stored: the run directory, the
cache, the temp directory and the home directory are replaced by
placeholders, so sharing a bundle does not disclose the layout of the
machine that produced it. Recognisable credentials — common token formats,
private keys, bearer tokens, credentials in URLs, and the values of any
variables passed to a worker — are replaced as well. This is pattern based
and best effort: a secret that looks like ordinary text is not recognised.

## The worker command

`run` starts the operator's command as a host process in the worker copy,
with an allow-listed environment plus the variables the operator names. It
is treated as hostile to the evidence, not to the machine: afterwards the
base snapshot is re-digested, the change is held to the policy scope, the
candidate is frozen, and only then do the policy checks run on a fresh copy.
The command cannot choose or see the checks' results. Confining the command
itself to a container, with a model gateway for its credentials, is planned
[F2].

## Adapter contract

```go
type Adapter interface {
    Info() Info                                              // name, kind, model
    Propose(ctx context.Context, t Task, dir string) error  // change files under dir
}
```

Whatever an adapter does, the scope gate compares the resulting tree with
the base and rejects changes outside `allowed_paths` or inside
`protected_paths`. `Info().Kind` is recorded in the evidence; the kind
`deterministic-fixture` forces `evidence_class: "fixture"`. A model-backed
adapter in F2 uses this same contract.

## Run states

```mermaid
stateDiagram-v2
    [*] --> running
    running --> verified: all expected checks pass
    running --> failed: a check fails, is missing or times out
    running --> rejected: scope violation
    running --> cancelled: stopped by the operator
    running --> error: could not complete
    running --> interrupted: worker stopped renewing
    verified --> approved: F3
    approved --> published: F3
```

**[now]** Every run is recorded in a journal under the state directory, one
atomically replaced file per run. A running process renews its record on a
heartbeat; a record still marked running that has not been renewed is shown
as `interrupted`. The first terminal status wins. A bundle is written to a
temporary directory and renamed into place, so an interrupted run leaves no
bundle (AT-04, AT-09). `nonnofactory runs` lists them.

**[F1]** Resuming an interrupted run from its last completed step, with a
lease and fencing token per attempt so that a stale attempt cannot complete
a run a newer attempt owns (AT-05, AT-07).

## Side effects [F3]

Every external write (create branch, open Draft PR) is a durable operation
with a stable key. On an uncertain response the publisher reads back from the
provider before retrying. An approval names repo, action, exact candidate
commit, policy digest and evidence digest; a change to any of them expires
it (AT-16…AT-20).

## Evidence

Specified in [spec/evidence-v0.md](spec/evidence-v0.md): an in-toto
Statement in a DSSE envelope, so the signature and the subjects can be read
by tools that know nothing about this project. The format is versioned
separately from the CLI.

## MCP

`nonnofactory mcp` exposes `doctor`, `demo_run` and `evidence_verify` over
the Model Context Protocol. It deliberately does **not** expose `attest` or
replay of a repository bundle: both run commands from a policy, and over MCP
the client would be choosing that policy. See [MCP.md](MCP.md).

## Decisions

Architecture decisions are recorded in [adr/](adr/).
