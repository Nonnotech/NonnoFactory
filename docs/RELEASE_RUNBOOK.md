# Release runbook

Read this before touching release or deployment workflows. Steps marked
**[F2]** or **[F4]** are not automated yet; until they are, a release is a
tagged source release only.

## Roles

| Role | Does | Must not |
| --- | --- | --- |
| Release operator | Runs this runbook, prepares the go/no-go record | Approve their own release |
| Release approver | Signs off the go/no-go record | — |
| Maintainer | Merges to `main` through branch protection | Push to `main` directly |

## Pre-flight

1. Scope: the gate being released and the acceptance IDs it claims.
2. Exact Git SHA on `main`; CI green on that SHA on all supported platforms.
3. Every P0 case for the gate in [plan/acceptance.csv](plan/acceptance.csv)
   executed on that SHA; results recorded with command, exit status and
   artifact digest. Skipped or blocked cases are listed as such.
4. `CHANGELOG.md` updated; breaking changes called out.
5. Evidence schema version unchanged, or the change is documented in
   [spec/](spec/).

## Build and attest

1. Tag `vMAJOR.MINOR.PATCH` (annotated, signed) on the approved SHA.
2. **[F2]** CI builds binaries for the support matrix from the tag, with
   checksums and an SBOM.
3. **[F4]** Artifacts are signed and carry build provenance. Verify both on a
   clean machine before announcing.

## Verify delivery

On a clean environment, using only public instructions: install, run
`nonnofactory doctor`, `nonnofactory demo`, and `nonnofactory verify` on the
result. Record time and observations.

## Rollback and restore [F4]

Rehearse on staging with the approved fixture: roll the application back to
the previous version and run smoke; restore data on an isolated host and
measure RPO and RTO. Note external effects that need reconciliation.

## Go / no-go record

Scope, SHA, artifact digests, acceptance results, open blocking issues with
owners, rollback rehearsal result, approver and time. Promote only the
approved immutable release. After release, watch the agreed stabilisation
signals and close or escalate on actual data.

## Yanking a release

Mark the GitHub release as withdrawn with the reason, publish a fixed patch
version, never move or delete a tag.
