# Changelog

Notable changes are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/). Before 1.0, minor versions may
contain breaking changes. The evidence bundle format is versioned separately
(see `docs/spec/`).

## [Unreleased]

### Added

- `nonnofactory doctor`, `demo`, `verify` and `version`.
- Built-in pinned fixture with a real failing test and a deterministic
  adapter that is labelled as such in evidence.
- Evidence bundle format v0 (experimental): signed manifest, post-images,
  check logs, offline verification, replay from trusted local policy.
- Scope policy: allowed and protected paths enforced outside the worker.
- MCP stdio server with `doctor`, `demo_run` and `evidence_verify`.
