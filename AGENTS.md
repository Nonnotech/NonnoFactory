# Instructions for coding agents

Humans: see [CONTRIBUTING.md](CONTRIBUTING.md). This file is the short
version for agents working in this repository.

## Commands

```sh
gofmt -l cmd internal          # must print nothing
go vet ./...
go test ./...                  # integration tests run real checks; allow two minutes
go run ./cmd/nonnofactory demo
go run ./cmd/nonnofactory attest --base HEAD~1 --candidate HEAD   # this repo judged by its own policy
```

## Layout

- `cmd/nonnofactory` — CLI entry point. Thin; logic lives in `internal/app`.
- `internal/app` — operations shared by the CLI and the MCP server.
- `internal/factory` — the flow, `attest`, replay. `internal/evidence` — bundle format and verifier.
- `internal/policy`, `internal/runner`, `internal/workspace`, `internal/gitsrc` — trusted core.
- `internal/runlog` — durable run journal. `internal/redact` — credential redaction.
- `internal/mcp` — MCP server.
- `cmd/nonnobench`, `internal/bench`, `bench/` — NonnoBench: tasks with hidden tests, the
  harness that runs an agent alone and through NonnoFactory, and published results.
  Results are only ever added; a changed task is a new task. Holdout tasks stay in `.internal/`.
- `internal/evolve`, `evolution/` — measuring changes to the tool itself. The cases,
  the policy and the evaluator are protected: a change to them is escalated, and
  `evolution/ledger.jsonl` is only ever appended to by `nonnofactory evolve`.
- `nonnofactory.json` — the policy this repository is judged by.
- `internal/fixture/testdata` — pinned fixtures. Changing a byte changes the pin.
- `docs/spec/evidence-v0.md` — the normative bundle format.
- `docs/plan/backlog.csv`, `docs/plan/acceptance.csv` — work items and acceptance cases.
- `docs/CAPABILITIES.md` — what exists per area. `docs/FAILURE_LOG.md` — defects found, classified.
- `docs/audit/` — independent audits. Findings are never edited; only the status table is.
- `examples/live-run/testdata` — recorded evidence, verified byte for byte. Never edit it.

## Rules

1. Take work from the first `todo` backlog row whose dependencies are `done`.
   Keep a change proportional to one row.
2. Never weaken a trust boundary: no command, path scope or permission may
   come from a candidate, task text, model output, a bundle or an MCP client.
   Do not add MCP tools that take a repository, a policy or a command.
3. Do not report a check as passed unless it ran on the exact tree named.
   Failed, timed out, skipped and never-run are different results.
4. Fixture data stays labelled as fixture data, in code and in docs.
5. Standard library first. Justify any new dependency.
6. Changing the evidence format requires changing the spec and the verifier
   tests in the same change.
7. Update the README status table only for acceptance cases you executed, and
   mark the backlog row `done` only when its acceptance passes.
8. Do not edit `LICENSE`, `.github/workflows/` or release configuration
   unless the task is about them.
9. When you find a defect in the project itself, add it to
   `docs/FAILURE_LOG.md` with its class and the test that now covers it.
10. Run verification as its own step and read the result before you commit
    or publish; never chain a commit after a test run unconditionally.
11. Commits: Conventional Commits, signed off (`git commit -s`). Do not push
   to `main`, tag or publish releases.
