# NonnoBench tasks and results

The protocol, metric definitions and limitations are in
[docs/BENCHMARK.md](../docs/BENCHMARK.md). This directory holds the data.

- `tasks/<id>/` — one task: `task.json`, `repo/` (what the agent gets),
  `hidden/` (tests added at evaluation), `solution/` (reference solution).
  Each `repo/` is a Go module of its own; `go.mod` in this directory keeps
  all of it out of the NonnoFactory module.
- `agents/claude.sh` — the agent command used for the published executions.
- `results/<run id>/` — one execution: `manifest.json`, `runs.jsonl` and
  `report.md`. The per-run output and evidence under `runs/` stay on the
  machine that ran the execution and are not committed. Results are added,
  never edited or removed.

## Adding a task

1. Write `repo/` with a task statement, a `nonnofactory.json` whose
   protected paths include the visible tests, and visible tests that fail.
2. Write `hidden/` tests named `TestHidden...` (target: fail on the base) and
   `TestRegression...` (pass on the base), and a `solution/`.
3. `go run ./cmd/nonnobench calibrate` must print `ok` for it.
4. A task changes its digest with every byte. Results name the digest they
   were measured with; a changed task is a new task.
