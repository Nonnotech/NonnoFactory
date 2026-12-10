# Changelog

Notable changes are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/). Before 1.0, minor versions may
contain breaking changes. The evidence bundle format is versioned separately
(see `docs/spec/`).

## [Unreleased]

### Security

Fixes for the findings of the
[independent audit of 2026-12-08](docs/audit/2026-12-08-independent-audit.md).

- A commit can no longer hide files from the scope gate or rewrite them
  with `.gitattributes`: trees are read from the object database, not with
  `git archive`. Submodule entries are refused.
- A worker can no longer plant files in the candidate. The candidate must
  equal the files that passed the scope gate, copies never merge into an
  existing directory, and the worker has a directory tree of its own.
- Every check runs on its own copy of the tree, and a snapshot that changed
  while checks ran fails the run.
- `verify --replay` refuses to run anything chosen only by a bundle whose
  signer is not pinned. Name the base with `--base`, or pin the signer.
  Over MCP, only the fixture's recorded fix can be replayed.
- `apply` takes its path scope from the repository's policy, not from the
  bundle.
- The signing key is removed from logs, and no bundle is written when a
  file contains it or the value of a variable passed to the worker.
- The verifier rejects unlisted files in any directory, trailing data,
  repeated JSON members, malformed digests, control characters in
  descriptive members and several inconsistent statements it used to accept.
- Container images must be plain references pinned by a full digest.

### Changed

- **Breaking:** `verify --replay` on a repository bundle needs
  `--trusted-key` or `--base`. Replay also re-runs the base checks.
- **Breaking:** the MCP tool `demo_run` no longer takes `out_dir`.
- The version given at build time is now reported (it was ignored).
- `nonnofactory runs` lists the readable records when one is corrupt.
- Termination signals cancel a run like an interrupt does.

### Added

- When the agent of `nonnofactory run` exits non-zero or times out, its
  output and the changes it made are kept in `<run>.attempt/` in the output
  directory, with credentials and host paths removed. The record is not
  evidence: it is unsigned and unchecked, and `verify` rejects it.
- `nonnofactory evolve`: measure whether a change to the tool itself is an
  improvement. Both revisions run through the same cases, read from a
  revision the candidate cannot change; the outcome goes to a signed,
  hash-chained ledger whatever it is; only a person at a terminal can
  approve. See [docs/EVOLUTION.md](docs/EVOLUTION.md).
- `nonnofactory attest`: evidence about a commit in a local Git repository,
  judged by the policy of the base commit.
- `nonnofactory run`: a command, typically a coding agent, changes a private
  copy of the base commit; the result is judged like a commit.
- `nonnofactory apply`: put a verified candidate on a new branch as one
  commit that is checked to match the evidence.
- Credentials are redacted from stored logs.
- `nonnofactory demo-repo`: the demo fixture as a deterministic Git
  repository, for runs with a real agent.
- Evidence records the worker's measured duration.
- A recorded run with a live model, re-verified and replayed by the tests.
- `nonnofactory demo`: built-in pinned fixture with a real failing test and
  a deterministic adapter that is labelled as such in evidence.
- `nonnofactory verify`: offline verification, key pinning, required
  isolation level, and replay from the verifier's own trusted source.
- `nonnofactory doctor`, `inspect`, `runs`, `key`, `version`.
- Evidence bundle format v0 (experimental): an in-toto Statement v1 in a
  DSSE envelope signed with Ed25519, with post-images and check logs.
- Policy file `nonnofactory.json`: checks, allowed and protected paths,
  environment, container image.
- Container isolation for checks: no network, single mount, dropped
  capabilities, image pinned by digest.
- Durable run journal: status survives a restart and a killed run is
  reported as interrupted.
- Timeouts kill the whole process tree; host paths are redacted from logs.
- MCP stdio server with `doctor`, `demo_run` and `evidence_verify`.
