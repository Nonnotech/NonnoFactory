# DKIM verification: TASK-013

Implement TASK-013 of `docs/PLAN.md` (DKIM verification, REQ-027 to
REQ-031) as specified in `docs/REQUIREMENTS.md` and `docs/ARCHITECTURE.md`
and required by `acceptance/CONTRACT.md`. Replace the placeholder that
reports every signature as `unverifiable`, and make sure the
`sender-authenticity` finding (TASK-014) follows the real results: `fact`
only when a signature passes for the From domain.

Verification is offline: key records come only from the `--keys` file,
never from DNS or the network. A signature whose key record is missing,
revoked, unparseable or uses an unsupported algorithm is `unverifiable`
with a reason; a signature whose body hash or signature does not match is
`fail` with a reason.

The acceptance tests for this stage are `acceptance/dkim_test.go` with the
earlier ones. Write the unit tests that TASK-013 names. Attachment metadata
(TASK-015 to TASK-018) is a later task. If the design documents need
correcting, correct them in the same change and say what you changed.
