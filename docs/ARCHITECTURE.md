# Architecture and contracts

Status legend used in this document: **[now]** implemented and tested in this
repository, **[F1]…[F4]** planned for that gate in the [roadmap](ROADMAP.md).
If this document and the code disagree, the code and its tests win; open an
issue.

## One product flow

```mermaid
flowchart LR
    T[Task + exact base revision] --> S[Snapshot]
    S --> R[Base checks<br/>expected: fail]
    S --> W[Worker + adapter<br/>untrusted]
    W --> G[Scope gate<br/>allowed / protected paths]
    G --> F[Frozen candidate<br/>tree digest]
    F --> V[Independent verifier<br/>trusted profile]
    V --> E[Signed evidence bundle]
    E --> A[Approval bound to exact candidate]
    A --> P[Publisher<br/>Draft PR]
```

`task → snapshot → implement → independent checks → evidence → approval → publish`

## Trust boundaries

| Zone | Trusted? | Holds | Never holds |
| --- | --- | --- | --- |
| Policy (profile, scope, expected checks) | Yes | Command argv, timeouts, allowed and protected paths | Anything derived from the repo, the issue or a model |
| Orchestrator / run store | Yes | Run state, leases, outbox | Model credentials in logs |
| Worker + adapter | **No** | A writable copy of one repository | Publish tokens, signing keys, host paths |
| Verifier | Yes, independent of worker | A frozen copy of the candidate, trusted profile | The worker's workspace or its claims |
| Signer | Yes | Private signing key | — |
| Publisher [F3] | Yes | Scoped repo credentials | Ability to publish anything but the approved SHA |
| Model gateway [F2] | Yes | Provider keys, budget caps | — |

Rules that follow:

- Repository content, issue text, test output and model output are **data**.
  They can never widen scope, add commands or grant publish rights.
- Every action requested by a worker is checked against policy outside the
  model.
- The verifier never executes a command taken from an evidence bundle or
  from the workspace. Commands come from trusted policy only.

## Components

| Package | Responsibility | Status |
| --- | --- | --- |
| `cmd/nonnofactory` | CLI: `doctor`, `demo`, `verify`, `mcp`, `version` | now |
| `internal/workspace` | Copy a tree, compute the canonical tree digest | now |
| `internal/policy` | Policy type, digest, path scope rules | now |
| `internal/runner` | Run one trusted argv with timeout, bounded output, scrubbed env | now |
| `internal/adapter` | Typed adapter contract; deterministic fixture adapter | now |
| `internal/fixture` | Embedded pinned fixtures | now |
| `internal/evidence` | Bundle writer, signer, offline verifier | now |
| `internal/factory` | The flow above, end to end; replay | now |
| `internal/mcp` | MCP stdio server exposing the same operations | now |
| run store (SQLite), leases, recovery | Durable run state | F1 |
| container isolation | Pinned image, no network, single mount | F1 |
| model gateway + native harness | One API model, budget and tool limits | F2 |
| control service (PostgreSQL), GitHub App, publisher | Team beta | F3 |

## Isolation: what is and is not provided today

**[now]** Each phase runs in its own fresh temporary directory containing only
a copy of the tree. Checks run with an allow-listed environment, `GOPROXY=off`,
`GOWORK=off`, a private build cache, a timeout and a cap on captured output.
This protects the *evidence* from a sloppy worker. It is **not** a security
sandbox: a hostile test can still read the host filesystem and use the
network. Only run repositories you trust until F1 container isolation lands.

**[F1]** Pinned container image, no network by default, only the working copy
mounted, CPU/memory/pids limits. **[F4]** Egress policy and network separation
for the self-hosted service.

## Adapter contract

```go
type Adapter interface {
    Info() Info                                              // name, kind, model
    Propose(ctx context.Context, t Task, dir string) error  // edit files under dir
}
```

An adapter may only modify files under `dir`. Whatever it does, the scope gate
compares the resulting tree with the base and rejects changes outside
`allowed_paths` or inside `protected_paths`. `Info().Kind` is recorded in the
evidence; the kind `deterministic-fixture` forces `evidence_class: "fixture"`.
A real-model adapter in F2 uses this same contract.

## Run states

```mermaid
stateDiagram-v2
    [*] --> created
    created --> base_checked
    base_checked --> proposed
    proposed --> rejected: scope violation
    proposed --> frozen
    frozen --> verified: all expected checks pass
    frozen --> failed: any check fails / missing / timeout
    verified --> approved: F3
    approved --> published: F3
    created --> cancelled
    proposed --> cancelled
```

**[now]** States are held in memory for one process; a crashed run leaves no
bundle and therefore no verified status. **[F1]** States are persisted in
SQLite; each attempt owns a lease with a fencing token so that a stale or
cancelled attempt cannot complete a run (AT-04, AT-05, AT-06, AT-09).

## Side effects [F3]

Every external write (create branch, open Draft PR) is a durable operation
with a stable key. On an uncertain response the publisher reads back from the
provider before retrying. An approval names repo, action, exact candidate
SHA, policy digest and evidence digest; a change to any of them expires it
(AT-16…AT-20).

## Evidence

The bundle format is specified in [spec/evidence-v0.md](spec/evidence-v0.md).
It is the earliest candidate for adoption independent of this engine, and it
is versioned separately from the CLI.

## MCP

`nonnofactory mcp` speaks the Model Context Protocol over stdio so any
MCP-capable agent can call NonnoFactory. The server is a thin shell over the
same functions as the CLI: it has no additional authority, takes no commands
to execute from the client, and returns the same results. Tools today:
`doctor`, `demo_run`, `evidence_verify`. See [MCP.md](MCP.md).

## Decisions

Architecture decisions are recorded in [adr/](adr/). Deviations found during
implementation are resolved there with scope and evidence.
