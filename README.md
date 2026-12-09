# NonnoFactory

**Turn an issue into a review-ready change with evidence you can verify yourself.**

[![CI](https://github.com/Nonnotech/NonnoFactory/actions/workflows/ci.yml/badge.svg)](https://github.com/Nonnotech/NonnoFactory/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

Coding agents produce changes faster than people can trust them. NonnoFactory
judges a change by rules the change cannot touch, and hands the reviewer a
signed evidence bundle: the exact base, the exact candidate, the checks that
ran on each, and the policy that governed the run. The reviewer verifies it
on their own machine, without trusting the agent, the author or NonnoFactory.

It works two ways: judge a commit that already exists, whoever wrote it, or
hand a task to your coding agent and judge what comes back.

> **Pre-alpha.** The evidence format may still change. See [Status](#status).

## Try it in a minute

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
  base      check unit     FAIL (exit 1)
adapter   fixture/slugify (deterministic-fixture)
candidate sha256:c6c123b1…
  candidate check unit     PASS
verdict   verified (fixture evidence, process isolation)

evidence  …/.nonnofactory/evidence/20261208T103227Z-9cd48f
verify    nonnofactory verify "…" --trusted-key sha256:a78f7e5e… --replay
```

The test really fails on the pinned base and really passes on the candidate.
The fix is recorded data, and the evidence says so. Now check it, then break
it:

```sh
nonnofactory verify <bundle> --trusted-key <key id> --replay   # accepted
echo "// tampered" >> <bundle>/files/slug.go
nonnofactory verify <bundle>                                   # REJECTED
```

## Use it on your repository

1. Add a policy, `nonnofactory.json`, and commit it:

   ```json
   {
     "allowed_paths": ["**"],
     "protected_paths": ["tests/", ".github/"],
     "checks": [
       { "id": "test", "argv": ["go", "test", "./..."], "timeout_seconds": 900 }
     ]
   }
   ```

2. Let anyone — you, a colleague, an agent — commit a change on a branch.

3. Produce evidence about that commit:

   ```sh
   nonnofactory attest --base main --candidate my-branch
   ```

   The checks run on a snapshot of the base commit and of the candidate
   commit. The policy is read **from the base**, so the change cannot relax
   the checks that judge it, edit a protected test, or widen its own scope;
   such a change is refused and no evidence is written.

4. The reviewer verifies, and can re-run the checks on the base and on the
   candidate from their own clone:

   ```sh
   nonnofactory verify <bundle> --trusted-key <key id> --replay --repo .
   ```

   Replay executes the checks of the policy at the base commit. Without
   `--trusted-key` it therefore asks you to name that base yourself
   (`--base REV`), so that a bundle from a stranger cannot pick what runs.

### Or start from a task

```sh
nonnofactory run --task "Slugify must collapse repeated separators" \
  --pass-env ANTHROPIC_API_KEY -- claude -p "$(cat issue.md)"
nonnofactory apply <bundle> --branch fix/slugify
```

To try this without touching a repository of your own,
`nonnofactory demo-repo DIR` creates a small one with a failing test, a task
and a policy.

`run` gives the command a private copy of the base commit and a reduced
environment: the variables a program needs to start (`PATH`, the home and
temporary directories, locale, and similar) plus the variables you name;
tokens and other credentials in your shell are not passed. It still runs as
you: it can read what you can read, including the signing key. The task
is also available to it as `NONNOFACTORY_TASK` and `NONNOFACTORY_TASK_FILE`.
Whatever it leaves behind is judged exactly like a commit. An agent that
edits a protected test to make it pass gets no evidence at all. `apply` puts
the verified result on a new branch as one commit and confirms that the
commit is byte-for-byte the candidate that was judged. Your working tree is
never touched. Any command works; nothing here is specific to one agent.

For code you do not trust, add an `image` to the policy and pass
`--isolation container`: each check then runs in a fresh container with no
network, only the snapshot mounted, and none of your environment. Details in
[docs/POLICY.md](docs/POLICY.md).

## How it works

```mermaid
flowchart LR
    T[Task + exact base] --> R[Base checks]
    R --> W[Change<br/>untrusted]
    W --> G[Scope gate]
    G --> F[Frozen candidate]
    F --> V[Independent checks<br/>trusted policy]
    V --> E[Signed evidence]
```

- **The change never grades itself.** Checks run on a frozen snapshot, with
  commands that come from trusted policy.
- **Scope is enforced from outside.** Touching a protected path, or the
  policy file, is refused.
- **Evidence is a standard attestation.** An
  [in-toto](https://in-toto.io) Statement in a
  [DSSE](https://github.com/secure-systems-lab/dsse) envelope, signed with
  Ed25519, next to the post-images and logs. The format is
  [specified](docs/spec/evidence-v0.md).
- **It says what it proves.** A check that failed on the base and passes on
  the candidate is a fix. Checks that pass on both show no regression, and
  the evidence does not claim more.
- **Replay does not trust the bundle.** It rebuilds both trees from your own
  copy, takes commands from your policy, never from the bundle, re-runs the
  base and the candidate checks, and refuses to run anything that only an
  unpinned bundle chose.
- **Bundles are made to be shared.** Host paths, recognisable credentials,
  the values of passed variables and the signing key are removed from logs,
  and no bundle is written if a changed file contains one of the latter two.
  Redaction is best effort; see [SECURITY.md](SECURITY.md).
- **A run does not vanish.** Every run is journaled; a run whose process
  died shows up as interrupted in `nonnofactory runs`, and leaves no bundle.
  If the journal cannot record a final status, the run says so.

## Use it from an agent (MCP)

`nonnofactory mcp` serves `doctor`, `demo_run` and `evidence_verify` over the
[Model Context Protocol](https://modelcontextprotocol.io) on stdio:

```json
{ "mcpServers": { "nonnofactory": { "command": "nonnofactory", "args": ["mcp"] } } }
```

An agent can check evidence. It cannot produce evidence about a repository
through MCP, because that would let it choose the commands that judge its
own work. Details in [docs/MCP.md](docs/MCP.md).

## Status

Updated only from acceptance cases that were executed. Cases are defined in
[docs/plan/acceptance.csv](docs/plan/acceptance.csv).

| Capability | State |
| --- | --- |
| Red → green on a pinned fixture (AT-01) | Works |
| Evidence about a commit in your own repository | Works for repositories without symbolic links or submodules |
| Offline verification, tampered or dishonest bundles rejected (AT-02, AT-03, AT-10, AT-11) | Works |
| Out-of-scope change rejected, no evidence written (AT-08) | Works |
| Container isolation: no network, single mount, no host environment (AT-12) | Works with Docker |
| Run status survives restart; killed run is reported, leaves no bundle (AT-09; the reporting half of AT-04) | Works. Resuming such a run is not started |
| MCP server | Works for the three tools above |
| Resuming an interrupted run; leases and fencing (AT-05, AT-07) | Not started |
| A command or coding agent as the worker; verified result applied to a branch | Works; one [recorded run with a live model](examples/live-run/README.md), re-verified in CI |
| Credentials and host paths redacted from stored logs (AT-26) | Works for known token formats and passed variables; best effort |
| Agent itself confined to a container | Not started; the agent runs as a host process |
| Release binaries | Workflow written, not yet run |
| Changes to NonnoFactory measured before promotion: same cases on both revisions, signed ledger, terminal-only approval ([how](docs/EVOLUTION.md)) | Works; ten regression cases, all about evidence integrity and scope |
| [NonnoBench](docs/BENCHMARK.md): the same agent alone and through NonnoFactory, hidden tests, control agents (AT-28) | Works. First execution: 126 runs, three models, 100% verified completion and no false completion in both harnesses; the tasks were too easy to separate them |
| Independent review | One [audit](docs/audit/2026-12-08-independent-audit.md) by reviewers of the same model family as the author; no human security review, no fuzzing |
| GitHub App and Draft PRs | Not started |

The test suite passes on Windows and Linux (amd64). macOS is covered by CI
only; the badge above shows the current result.

**Process isolation, the default, is not a sandbox.** A hostile check can
read your files and use the network. Use container isolation for code you do
not trust.

## Documentation

- [A recorded run with a live model](examples/live-run/README.md)
- [Capability map: what exists and what does not](docs/CAPABILITIES.md)
- [Vision and principles](docs/VISION.md)
- [Policy: what judges a change](docs/POLICY.md)
- [Architecture and trust boundaries](docs/ARCHITECTURE.md)
- [Evidence bundle specification](docs/spec/evidence-v0.md)
- [Roadmap](docs/ROADMAP.md)
- [Benchmark protocol](docs/BENCHMARK.md)
- [Failure log](docs/FAILURE_LOG.md)

## Contributing

Contributions are welcome. Start with [CONTRIBUTING.md](CONTRIBUTING.md);
coding agents should read [AGENTS.md](AGENTS.md). Security issues go through
[SECURITY.md](SECURITY.md), not public issues.

## License

[Apache-2.0](LICENSE)
