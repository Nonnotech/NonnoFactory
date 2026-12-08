# NonnoFactory

**Turn an issue into a review-ready change with evidence you can verify yourself.**

[![CI](https://github.com/Nonnotech/NonnoFactory/actions/workflows/ci.yml/badge.svg)](https://github.com/Nonnotech/NonnoFactory/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

Coding agents produce changes faster than people can trust them. NonnoFactory
runs a change through a fixed flow and hands the reviewer a signed evidence
bundle: the exact base, the exact candidate, the checks that failed before
and passed after, and the policy that governed the run. The reviewer verifies
it on their own machine, without trusting the agent or NonnoFactory.

> **Pre-alpha.** Today this is a local proof on a built-in fixture. It does
> not yet run on your repository or call a model. See [Status](#status).

## Try it

Requires Go 1.22 or newer.

```sh
go install github.com/Nonnotech/NonnoFactory/cmd/nonnofactory@latest

nonnofactory doctor
nonnofactory demo
```

```text
DEMO: built-in fixture with a deterministic adapter. The checks are real; the fix is recorded data.
task      Slugify must collapse runs of separators and trim the ends
base      sha256:018dbef8…
  base      check unit   FAIL (exit 1)
adapter   fixture/slugify (deterministic-fixture)
candidate sha256:c6c123b1…
  candidate check unit   PASS
verdict   verified (fixture evidence)

evidence  …/.nonnofactory/evidence/20261208T094651Z-355f08
verify    nonnofactory verify "…" --trusted-key sha256:dd705c6a… --replay
```

The test really fails on the pinned base and really passes on the candidate.
The fix itself is recorded data, and the evidence says so.

Now check the evidence, then break it:

```sh
nonnofactory verify <bundle> --trusted-key <key id> --replay   # accepted
echo "// tampered" >> <bundle>/files/slug.go
nonnofactory verify <bundle>                                   # REJECTED
```

## How it works

```mermaid
flowchart LR
    T[Task + exact base] --> R[Base checks<br/>must fail]
    R --> W[Worker<br/>untrusted]
    W --> G[Scope gate]
    G --> F[Frozen candidate]
    F --> V[Independent checks<br/>trusted commands]
    V --> E[Signed evidence]
```

- **The worker never grades itself.** Checks run on a frozen copy of the
  candidate, with commands that come from trusted policy.
- **Scope is enforced outside the worker.** A change that touches a test or
  any path outside the allowed set is rejected and produces no evidence.
- **Evidence is portable.** A bundle is a directory with a manifest,
  post-images, logs and an Ed25519 signature. The format is
  [specified](docs/spec/evidence-v0.md) so other tools can read and write it.
- **Replay does not trust the bundle.** It rebuilds the candidate from a
  trusted base and runs commands from local policy, never from the bundle.

## Use it from an agent (MCP)

`nonnofactory mcp` serves the same operations over the
[Model Context Protocol](https://modelcontextprotocol.io) on stdio:

```json
{ "mcpServers": { "nonnofactory": { "command": "nonnofactory", "args": ["mcp"] } } }
```

Tools: `doctor`, `demo_run`, `evidence_verify`. The server has no authority
the CLI does not have. Details in [docs/MCP.md](docs/MCP.md).

## Status

Updated only from acceptance cases that were executed. Cases are defined in
[docs/plan/acceptance.csv](docs/plan/acceptance.csv).

| Capability | State |
| --- | --- |
| Red → green on a pinned fixture, from the CLI (AT-01) | Works |
| Offline verification of a bundle (AT-02) | Works |
| Tampered or dishonest bundle rejected (AT-03, AT-10, AT-11) | Works |
| Out-of-scope change rejected, no evidence written (AT-08) | Works |
| Host secrets kept out of the check environment (AT-12) | Environment only; no sandbox yet |
| MCP server | Works for the three tools above |
| Persisted runs, recovery after a crash (AT-04–07, AT-09) | Not started |
| Container isolation | Not started |
| Runs on your own repository, with a real model | Not started |
| GitHub App and Draft PRs | Not started |

Developed and tested on Windows (amd64). CI is configured to run the suite
on Linux, macOS and Windows; the badge above shows the current result.

**Isolation today is not a sandbox.** Checks run in a temporary copy with a
scrubbed environment, but a hostile test could still read your files or use
the network. Until container isolation lands, only run code you trust.

## Documentation

- [Vision and principles](docs/VISION.md)
- [Roadmap](docs/ROADMAP.md)
- [Architecture and trust boundaries](docs/ARCHITECTURE.md)
- [Evidence bundle specification](docs/spec/evidence-v0.md)
- [Benchmark protocol](docs/BENCHMARK.md)

## Contributing

Contributions are welcome. Start with [CONTRIBUTING.md](CONTRIBUTING.md);
coding agents should read [AGENTS.md](AGENTS.md). Security issues go through
[SECURITY.md](SECURITY.md), not public issues.

## License

[Apache-2.0](LICENSE)
