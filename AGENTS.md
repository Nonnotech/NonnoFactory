# Instructions for coding agents

Humans: see [CONTRIBUTING.md](CONTRIBUTING.md). This file is the short
version for agents working in this repository.

## Commands

```sh
gofmt -l cmd internal          # must print nothing
go vet ./...
go test ./...                  # integration tests run `go test` on a fixture; allow a minute
go run ./cmd/nonnofactory demo
```

## Layout

- `cmd/nonnofactory` — CLI entry point. Thin; logic lives in `internal/app`.
- `internal/app` — operations shared by the CLI and the MCP server.
- `internal/factory` — the flow. `internal/evidence` — bundle format and verifier.
- `internal/policy`, `internal/runner`, `internal/workspace` — trusted core.
- `internal/fixture/testdata` — pinned fixtures. Changing a byte changes the pin.
- `docs/spec/evidence-v0.md` — the normative bundle format.
- `docs/plan/backlog.csv`, `docs/plan/acceptance.csv` — work items and acceptance cases.

## Rules

1. Take work from the first `todo` backlog row whose dependencies are `done`.
   Keep a change proportional to one row.
2. Never weaken a trust boundary: no command, path scope or permission may
   come from repository content, task text, model output or a bundle.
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
9. Commits: Conventional Commits, signed off (`git commit -s`). Do not push
   to `main`, tag or publish releases.
