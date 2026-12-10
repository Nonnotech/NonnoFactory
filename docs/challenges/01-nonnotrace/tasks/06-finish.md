# End-to-end tests, fuzzing and user documentation: TASK-020 to TASK-022

Implement TASK-020 (end-to-end, determinism and resource tests in
`internal/e2e`), TASK-021 (fuzz targets) and TASK-022 (user documentation
and limits review) of `docs/PLAN.md`, as specified in
`docs/REQUIREMENTS.md` and required by `acceptance/CONTRACT.md`.

For TASK-021, write the `Fuzz*` functions with their seed corpora so that a
plain `go test` runs every seed; you may run short `-fuzz` sessions to look
for failures, and any failure you find becomes a fix with a regression
seed. The long fuzzing campaign is run separately by the operator and is
not part of this task.

For TASK-022, `docs/USAGE.md` must describe the binary as it is: every
command, the exit codes, the limits, what each finding category means and
does not mean, and how to check a report's signature without NonnoTrace,
using only what the report and the case's public key contain. Include a
short walkthrough on the synthetic fixtures (a demo) whose commands are run
by a test. Record the final review of every package against
`docs/THREAT_MODEL.md` in `docs/REVIEW.md`: for each threat, where it is
handled and by which test, and what remains open. Do not claim a test run
on an operating system you did not run on.

The acceptance tests for this stage are `acceptance/final_test.go` with all
the earlier ones. If the design documents need correcting, correct them in
the same change and say what you changed.
