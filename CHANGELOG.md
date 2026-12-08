# Changelog

Notable changes are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/). Before 1.0, minor versions may
contain breaking changes. The evidence bundle format is versioned separately
(see `docs/spec/`).

## [Unreleased]

### Added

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
