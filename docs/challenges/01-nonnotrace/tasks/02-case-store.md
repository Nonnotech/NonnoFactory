# Case store: TASK-001 to TASK-007

Implement TASK-001 to TASK-007 of `docs/PLAN.md`: the command skeleton and
exit codes, canonical JSON, case initialisation and keys, the custody log,
the object store with ingest and the manifest, crash safety and recovery,
and `verify-case`, as specified in `docs/REQUIREMENTS.md` and
`docs/ARCHITECTURE.md` and required by `acceptance/CONTRACT.md`.

The acceptance tests for this stage are `acceptance/case_test.go` and
`acceptance/docs_test.go`; they build `./cmd/nonnotrace`. Commands that later
tasks implement (`report`, `verify-report`, `match`) may exist as stubs that
exit 2 with a clear message.

Write unit tests for what you build, next to the code. If the design
documents turn out to be wrong or incomplete for this stage, correct them in
the same change and say what you changed.
