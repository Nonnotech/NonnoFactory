# ADR-0003: A command as the worker

Date: 2026-12-08 · Status: accepted

## Decisions

1. **`run` takes any command, not a specific agent or model API.** Agents
   change faster than this project can integrate them. A command line is the
   one interface they all have, so the flow works with all of them today and
   needs no credentials of its own.
2. **The command gets a minimal environment** plus variables the operator
   names. Their values are treated as secrets and removed from stored output.
3. **The command is hostile to the evidence, not to the machine.** It runs as
   a host process. After it exits, the base snapshot is re-digested, the
   change is held to scope and frozen, and the checks run on a fresh copy it
   never saw. Confining the command itself is future work.
4. **The candidate of a run is a tree, not a commit.** Evidence identifies it
   by tree digest and base commit. `apply` creates the commit later, on a
   private index, and refuses unless the commit's tree digest equals the
   evidence. The repository's working tree, index and HEAD are never touched.
5. **Stored output is redacted** for host paths and recognisable credentials.
   This is best effort and documented as such.
6. **Not exposed over MCP**, for the reason given in ADR-0002.

## Consequences

- Tested with a scripted agent that fixes, cheats, fails or does nothing. A
  recorded run with a live model is still owed (NF-039).
- The executable bit of new files is not preserved by `apply`; existing
  files keep their mode.
