# Parsing, the isolated worker and the signed report: TASK-008 to TASK-012, TASK-014, TASK-019

Implement TASK-008 (limits and RFC 5322 header parsing), TASK-009 (MIME
parser), TASK-010 (worker process), TASK-011 (report building, signing and
the `report` command), TASK-012 (`verify-report`), TASK-014 (findings:
sender authenticity and header observations) and TASK-019 (redaction) of
`docs/PLAN.md`, as specified in `docs/REQUIREMENTS.md` and
`docs/ARCHITECTURE.md` and required by `acceptance/CONTRACT.md`.

DKIM verification (TASK-013) and attachment metadata (TASK-015 to TASK-018)
are later tasks. Until then `dkim` lists each DKIM-Signature header with
result `unverifiable` and a reason saying verification is not implemented,
`attachments` lists each attachment with its hash, size and types and an
empty `metadata`, and `sender-authenticity` is `insufficient_evidence`.

The acceptance tests for this stage are `acceptance/report_test.go` with the
earlier ones. Write unit tests for the parser and the worker protocol,
including malformed and hostile input. If the design documents need
correcting, correct them in the same change and say what you changed.
