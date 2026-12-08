# Benchmark protocol

Status: **preregistration draft. No benchmark has been run.** No performance
claim about NonnoFactory may be made until results produced under this
protocol are published with raw data.

## Question

With the same agent, model, inputs and budget, does running a task through
NonnoFactory raise the share of changes that are review-ready, and at what
cost?

## Design

- **Tasks.** Ordinary, authorised maintenance tasks from public repositories,
  each pinned to a source revision, each with held-out checks the agent never
  sees. The task list, revisions and seeds are committed before any run.
- **Arms (paired per task).** A: the agent alone. B: the same agent, model
  and budget through NonnoFactory. Full-product comparisons against other
  tools are a separate table, with capability mismatches described.
- **Calibration.** Public fixtures in this repository first.
- **Budget.** Approved per-task model budget, recorded as spent, not planned.

## Recorded for every run

Provider, model version, actual spend, hardware, image digest, task seed,
tool versions, wall time, and the terminal outcome. Every outcome is kept:
success, failure, timeout, infrastructure error, unsupported task.

## Metrics

- Review-ready rate: held-out checks pass on the exact candidate, scope
  respected.
- Paired difference B − A with confidence intervals clustered by task.
- Time to verified result.
- Total cost per valid result (model, compute, CI).
- Recovery rate under injected interruption.

## Publication rules

- Raw redacted outcomes as CSV/JSON, plus a pinned reproduction command.
- Fixed-model attribution is reported separately from full-product comparison.
- Any public claim is scoped to this benchmark and must match the data,
  including results unfavourable to NonnoFactory.
