# Roadmap

Mission and principles are in [VISION.md](VISION.md).

> **Turn an issue into a review-ready change with evidence you can verify yourself.**

The first product is a local CLI that turns a task description and an exact
repository revision into a reviewable diff with checks another person can
repeat. GitHub Draft PRs and a self-hosted service follow in separate
releases.

## The first five minutes

| Minute | The user sees | Check |
| --- | --- | --- |
| 1 | Install, `nonnofactory doctor`, the demo command | Works from a fresh environment using only public instructions |
| 2–3 | The original test fails, the diff appears, an independent check runs | Both outcomes recorded with exact tree digests and commands |
| 4 | Summary, duration, evidence location | `nonnofactory verify` checks digests, scope, policy and signature |
| 5 | The shortest path to a run on their own repository | Permissions, what is sent to a model, who approves publish |

The demo uses a small public fixture and an adapter that is explicitly
labelled deterministic. The verifier really runs the test.

## Scope and architecture decisions

1. **Local first.** Go CLI and core, run state in plain files on local disk,
   one isolated worker per attempt. A control service with PostgreSQL arrives for team use
   under the same run and evidence contracts.
2. **One product flow.** `task → change → independent checks → evidence →
   approval/publish`. It starts by judging commits that already exist, from
   any author or agent. Driving a model directly comes next, behind the same
   adapter contract.
3. **Minimal native format.** One policy file with strict validation, and a
   standard attestation (in-toto and DSSE) as output.
4. **Verification lives outside the agent's workspace.** See
   [ARCHITECTURE.md](ARCHITECTURE.md).
5. **Publishing follows permissions.** The runner is restricted; the control
   service holds scoped credentials and opens a Draft PR only for the exact
   approved commit. Humans merge through existing repository rules.
6. **Open source.** Apache-2.0.
7. **Agent-neutral through MCP.** NonnoFactory is callable from any
   MCP-capable agent, with no more authority than the CLI.

## Gates

| Gate | Release | What the user gets | Exit condition |
| --- | --- | --- | --- |
| F0 | Baseline | Clean checkout, first fixture, scope decisions | Known commit, commands and first-flow criterion |
| F1 | Local proof | One task from red test to verified diff and offline evidence | Someone else repeats it from a clean checkout, corrupts a digest and is refused, kills the worker and confirms recovery |
| F2 | v0.1 alpha | Demo without an API key, runs on your own repo with one supported model, docs, release binaries, MCP server | External testers finish the demo unaided; independently verified real runs; support matrix published |
| F3 | GitHub beta | GitHub App, dashboard, job queue, retry, Draft PR, small-team use | Pilot repositories; a duplicate event gives one result; SHA pin; worker recovery; restore test |
| F4 | Self-hosted v1 | Stable packaging, RBAC, audit, supported upgrade, monitoring, backup | Signed artifacts, load/soak, restore on a second host, application rollback |
| F5 | After v1 | Wider integrations, more recipes | Each extension has evidence of demand and an owner |

No dates are promised. Work items are in [plan/backlog.csv](plan/backlog.csv)
and acceptance cases in [plan/acceptance.csv](plan/acceptance.csv).

## Current status

See the status table in the [README](../README.md#status), updated only from
executed acceptance cases, and the [capability map](CAPABILITIES.md) for
every area including those not started.

## Quality targets

| Area | Initial target | Evidence for v1 |
| --- | --- | --- |
| Acceptance errors | Every required check bound to exact commit, profile and policy digest | All P0 cases pass on the release candidate; wrong digest, old SHA and incomplete check set block publish |
| Reliability | Process restart restores status; one event never opens two PRs | Concurrency, interrupted worker, slow GitHub API and lost-response tests with correct reconciliation |
| Privacy and rights | Local CLI by default; every privileged action has identity and scope | Authorised repo, workspace isolation, RBAC, redaction, audit with retention |
| Execution | Ephemeral worker, separate verifier | Profile with limits and egress rules, verified reproduction on declared platforms |
| Operations | One clear install, a reachable support path | Proposed RPO ≤ 15 min and RTO ≤ 2 h on the reference topology, shown by a measured restore |
| Performance | Local demo within three minutes after install on a documented host | P95 of evidence export and orchestration overhead, human review time shown separately |

v1 means **a supported self-hosted install for one organisation**. A
multi-tenant hosted service is out of scope.

## Later, each only after its first proof

| Idea | First proof | Next step |
| --- | --- | --- |
| Workflow engine and open protocol | No step outside declared inputs and policy; verifier outside the control service | More CI and Git providers, tested workflow migrations |
| Multiple agents | A second adapter behind the same contract | Dependent work packages, parallel tasks on independent snapshots |
| Simulation and proof | Controlled failure and recovery scenarios with signed evidence | Event replay, multiple independent verifiers |
| Project context | Linked versions and context sources on every result | Scoped repo index with origin and deletion |
| Capacity and cost | Reliable per-run limit, known cost per result | Pools, scheduling, model choice by measured price and quality |
