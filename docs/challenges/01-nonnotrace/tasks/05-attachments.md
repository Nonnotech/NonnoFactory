# Attachments, metadata and match: TASK-015 to TASK-018

Implement TASK-015 (attachments, type detection and the `match` command),
TASK-016 (PDF metadata), TASK-017 (OOXML metadata) and TASK-018 (image
metadata) of `docs/PLAN.md`, as specified in `docs/REQUIREMENTS.md` and
`docs/ARCHITECTURE.md` and required by `acceptance/CONTRACT.md`. Redaction
(TASK-019) already exists: make sure it also covers the new metadata.

Metadata is read from the attachment bytes only, inside the isolated worker,
within the limits of REQ-017. Nothing in an attachment is executed, rendered
or fetched. Metadata values are reported as what the file claims, never as
facts about a person.

The acceptance tests for this stage are `acceptance/attachments_test.go`
with the earlier ones. Write the unit tests the plan names, including
malformed, truncated and hostile files. End-to-end tests, fuzzing and user
documentation (TASK-020 to TASK-022) are a later task. If the design
documents need correcting, correct them in the same change and say what you
changed.
