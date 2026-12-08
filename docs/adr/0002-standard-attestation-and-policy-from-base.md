# ADR-0002: Standard attestation format, policy from the base, container isolation

Date: 2026-12-08 · Status: accepted · Supersedes items 5, 7 and 8 of ADR-0001

## Decisions

1. **Evidence is an in-toto Statement v1 in a DSSE envelope.** The first
   format was a project-specific manifest with a detached signature. Nothing
   outside this project could read it. With in-toto and DSSE, the signature
   is checkable by any DSSE library and the subjects by any in-toto consumer;
   only the predicate is ours. The subjects are the candidate (tree digest
   and, for Git, the commit id) and the post-images.
2. **The public key still travels with the bundle** as a hint. Integrity is
   checkable by anyone; origin needs a pinned key id. Keyless signing through
   a transparency log is left for later, when there is a hosted identity to
   bind to.
3. **`attest` judges existing commits.** The first real use is not driving an
   agent but answering "can I trust this commit?" for a commit anyone made.
   This works with every agent today and needs no model integration.
4. **Policy is read from the base commit, never from the candidate**, and a
   policy file in the repository is protected automatically. Otherwise a
   change could relax its own checks.
5. **`attest` and repository replay are not exposed over MCP.** Both run
   commands from a policy, and an MCP client could choose that policy. The
   MCP surface stays limited to operations whose commands are built in.
6. **Container isolation is opt-in and recorded.** Docker is not available
   everywhere, so the default stays process isolation; the evidence records
   which was used and a verifier can require a level. Images must be pinned
   by digest.
7. **Runs are journaled in plain files with a heartbeat** instead of a
   database. It is enough to make status survive a restart and to detect a
   dead worker, with no dependency. A database is introduced when attempts
   become resumable.
8. **A tree for a Git commit is `git archive` output with line-ending
   conversion disabled**, so a commit has one tree digest on every platform.
   *Replaced after the audit of 2026-12-08 (finding A-01):* `git archive`
   obeys `.gitattributes` in the commit, which let a commit hide files from
   the scope gate. The tree is now read blob by blob from the object
   database; see section 3 of the specification.

## Consequences

- The bundle layout changed (`attestation.dsse.json`, `public-key.json`).
  Nothing had been released, so there is no migration.
- Repositories with symbolic links or submodules are refused for now.
- With process isolation a check can still reach the host; the documentation
  says so wherever isolation is mentioned.
