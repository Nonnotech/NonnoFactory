# Contributing

Thank you for helping. This page is everything you need for a first pull
request.

## Set up

```sh
git clone https://github.com/<you>/NonnoFactory.git   # your fork
cd NonnoFactory
make check        # gofmt, vet, tests — the core of what CI runs; CI adds three platforms, the race detector, a vulnerability scan and cross-compilation
go run ./cmd/nonnofactory demo
```

Requirements: Go 1.22+. `make` is optional; the commands are in the
[Makefile](Makefile).

## Find something to do

- Issues labelled `good first issue` or `help wanted`.
- The first `todo` row in [docs/plan/backlog.csv](docs/plan/backlog.csv)
  whose dependencies are `done`. Comment on or open an issue before starting
  anything larger than a day, so nobody duplicates work.

## Workflow

1. Fork, then branch from `main`: `feat/…`, `fix/…`, `docs/…`, `chore/…`.
2. Make one coherent change. Add or update tests for changed behaviour.
3. Run `make check`.
4. Sign off every commit: `git commit -s`. This certifies the
   [Developer Certificate of Origin](https://developercertificate.org/):
   you wrote the change or have the right to submit it under Apache-2.0.
5. Open a pull request. **The PR title must be a
   [Conventional Commit](https://www.conventionalcommits.org/)**, because PRs
   are squash-merged and the title becomes the commit:

   ```
   feat(evidence): record git commit for repository sources
   fix(runner): report killed processes as failures
   docs: explain key pinning
   ```

   Types: `feat`, `fix`, `docs`, `test`, `refactor`, `perf`, `build`, `ci`,
   `chore`, `revert`. Add `!` for a breaking change.

A maintainer reviews within a few working days. CI must be green.

## What we look for

- **Honest evidence.** Never report a check as passed that did not run. A
  fixture is labelled as a fixture. Tests assert real behaviour.
- **Trust boundaries hold.** Nothing from a repository, an issue, a model or
  an evidence bundle may choose commands, widen scope or grant rights. See
  [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).
- **Small and plain.** Standard library first. A new dependency needs a
  reason in the PR description.
- **Format changes come with the spec.** Changing the evidence bundle means
  changing [docs/spec/](docs/spec/) in the same PR.
- **Docs state facts.** The README status table changes only when an
  acceptance case has actually been executed.

## Using AI assistants

Welcome, with the same bar as any other change: you have read and understood
what you submit, you ran the tests, and you sign off on it. Point your agent
at [AGENTS.md](AGENTS.md).

## Reporting bugs and asking questions

Bugs and feature requests: GitHub Issues, using the templates. Questions:
GitHub Discussions. Security problems: [SECURITY.md](SECURITY.md).

## Conduct

By participating you agree to the [Code of Conduct](CODE_OF_CONDUCT.md).
