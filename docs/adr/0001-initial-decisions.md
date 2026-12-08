# ADR-0001: Initial decisions

Date: 2026-12-08 · Status: accepted; items 5, 7 and 8 superseded by ADR-0002

## Decisions

1. **Language of the project is English.**
2. **Licence: Apache-2.0.**
3. **Go, standard library only, for the first slice.** No third-party
   dependencies until one is needed.
4. **Snapshots are identified by a canonical tree digest**, not a Git commit,
   so that fixtures work without Git. Git commit identity is added for real
   repositories in NF-034.
5. **Evidence is signed with a local Ed25519 key.** A bundle proves integrity
   by itself and origin only when the verifier pins the key.
6. **Replay never executes commands from a bundle.** Commands come from
   trusted local policy whose digest must match.
7. **Isolation today is a temporary copy with a scrubbed environment**, and
   is documented as not being a security sandbox. Containers follow in NF-020.
8. **Run state is in memory in the first slice.** Persistence, leases and
   recovery follow.
9. **MCP server ships early** (NF-036) so existing agents can call the same
   operations. It adds no authority over the CLI.
10. **Git model:** trunk-based, squash merge, Conventional Commits, DCO,
    SemVer tags. See `docs/MAINTAINING.md`.

## Consequences

Claims in the README are limited to what the acceptance cases executed on the
current commit show.
