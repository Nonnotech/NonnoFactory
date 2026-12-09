# Capability map

Where each area of the product stands. "Today" lists only what is
implemented and covered by tests in this repository. "Next" names the
backlog item ([plan/backlog.csv](plan/backlog.csv)) that moves it forward,
or says that nothing is planned yet. Areas are parts of one program, not
separate services.

The lifecycle the project is aiming at is
`intent → requirements → design → implementation → verification → release → operation`.
Today it covers implementation by an external agent, and verification.

## Core: implemented

| Area | Today | Next |
| --- | --- | --- |
| Independent verification | Policy checks on a frozen snapshot of base and candidate; result bound to a tree digest; missing, failed and timed-out checks are distinct | Multiple independent verifiers (after v1) |
| Evidence and provenance | in-toto Statement in a DSSE envelope, Ed25519, offline verification, replay from the verifier's own source | Identity-bound signing and a transparency log (NF-077) |
| Security and policy | Policy from the base commit only; allowed and protected paths; policy file self-protected; strict parsing | Approval bound to exact candidate (NF-054) |
| Workspace isolation | Fresh copy per phase; worker never shares a directory with the verifier; base re-digested after the worker | — |
| Execution sandbox | Container per check: no network, single mount, dropped capabilities, pinned image. Host process as the default | Agent confined too (NF-032); egress policy (NF-072) |
| Git handling | Exact commits read blob by blob from the object database, so attributes in a commit cannot hide or rewrite files; revisions validated; commit built on a private index and checked against the evidence | Symbolic links and submodules (not scheduled) |
| Agent runtime | Any command as the worker, minimal environment, timeout with process-tree kill | Tool boundaries enforced outside the agent (NF-032) |
| Secrets | Host credentials dropped from workers and checks; known token formats and passed values redacted from stored output | Credentials held by a gateway, never by the agent (NF-030) |
| Recovery | Durable run journal; killed run reported as interrupted; bundle appears atomically | Resume from the last completed step, with fencing (NF-018) |
| Human approval | A person chooses the base and applies the result to a branch; nothing merges or deploys | Approval records (NF-054) |
| Developer experience | One binary, no dependencies, demo without an account, deterministic demo repository, MCP server for verification | Release binaries (NF-037); quickstart and support matrix (NF-038) |
| Self-improvement | `nonnofactory evolve`: two revisions of the tool through the same protected cases and an optional holdout; fixed decision rule; signed, hash-chained ledger that keeps rejected experiments; approval only at a terminal; rollback recorded | Analysis of run data (plans, tokens, tool calls), which no run records yet; cases about agent quality |
| Benchmark | NonnoBench: seven Go tasks with hidden tests (two private holdout), the same agent alone and through NonnoFactory, control agents that validate the evaluator, raw records and computed reports; one execution with a live model ([protocol](BENCHMARK.md)) | An agent with a shell (NF-109); the suites not yet covered (NF-110, NF-111) |
| Documentation | Specification, policy guide, architecture, decision records, recorded example | — |

## Started or specified, not implemented

| Area | Today | Next |
| --- | --- | --- |
| Cost and token accounting | Agent wall time measured; cost only as reported by the agent, unverified | Metered by a gateway with a budget cap (NF-030) |
| Model gateway | None; the agent brings its own credentials | NF-030 |
| Release engineering | Workflow with checksums and build provenance written; never run | First tagged release (NF-037) |
| Durable workflow | One fixed flow, journaled | Queue, outbox and leases (NF-051) |
| Agent capability registry | Adapter contract with a recorded kind | Second adapter and a capability matrix (NF-059) |

## Not started

| Area | Depends on |
| --- | --- |
| Intent and requirements: turning a request into testable acceptance criteria | Evidence that pilots need it; today the task and the checks are written by people |
| Architecture and research assistance | Same |
| Project knowledge and context selection | A measured context problem in pilot repositories (NF-092) |
| Task dependency planning, parallel work packages | A reliable single task first (NF-091) |
| Scheduling and resource management | Queue (NF-051) |
| Code and test intelligence beyond running the policy checks | Benchmark results that show where checks are insufficient |
| Team service, dashboard, publication of Draft PRs | NF-050 to NF-058 |
| Deployment orchestration and operations | v1 gate (NF-070 to NF-081); deployment stays with the customer's own pipeline |
| Plugins and SDK | A stable adapter contract and evidence format (after v1 freeze) |
| Simulation environment | After failure-injection cases exist for the durable workflow |
| Self-improvement of the factory | A benchmark that the candidate version cannot modify (NF-041 first) |
| Portfolio view across repositories | Team service |

## Rules that hold in every area

- A claim is never accepted as proof. See the recorded run in
  [examples/live-run](../examples/live-run/README.md) for a case where an
  agent's report and the evidence are different things.
- Fixture data is labelled as fixture data.
- Nothing is reported as done without an executed test or acceptance case.
- Defects found while building the project are recorded in
  [FAILURE_LOG.md](FAILURE_LOG.md) with their class and the regression test
  that now covers them.
