# Maintaining: branches, merges and releases

## Model

Trunk-based development with short-lived branches and pull requests.

- `main` is the only long-lived branch. It is always releasable.
- External contributors fork and open a PR. Maintainers branch in the
  repository.
- Branch names: `feat/…`, `fix/…`, `docs/…`, `chore/…`.
- **Squash merge only.** The PR title becomes the commit on `main`, so the PR
  title must be a [Conventional Commit](https://www.conventionalcommits.org/).
  CI checks this.
- Linear history. No merge commits on `main`, no force pushes.
- Releases are annotated `vMAJOR.MINOR.PATCH` tags on `main`
  ([SemVer](https://semver.org/)). Before 1.0, minor versions may break.
- A `release/vX.Y` branch is created only when an older minor needs a patch
  while `main` has moved on. Fixes land on `main` first and are cherry-picked.
- Every commit carries a DCO sign-off (`git commit -s`).

## Repository settings to apply on GitHub

These cannot live in the repository; a repository admin applies them once.

**General**
- Allow squash merging only; default commit message "Pull request title".
- Automatically delete head branches.
- Enable private vulnerability reporting, Dependabot alerts, secret scanning
  and push protection.
- Enable Discussions.

**Ruleset for `main`**
- Require a pull request, 1 approval, review from Code Owners, dismissal of
  stale approvals, resolved conversations.
- Require status checks: `test (ubuntu-latest)`, `test (macos-latest)`,
  `test (windows-latest)`, `test (go.mod version)`, `lint`, `pr-title`,
  `dco`. The `evidence` job is informative and not required: it refuses pull
  requests that touch a protected path, which then need a maintainer.
- Require branches to be up to date, linear history, signed commits.
- Block force pushes and deletions. No bypass for admins.

**Ruleset for tags `v*`**
- Only maintainers may create; block update and deletion.

**Actions**
- Workflow permissions: read-only by default.
- Require approval for workflows from first-time contributors.

## Labels

`bug`, `enhancement`, `documentation`, `good first issue`, `help wanted`,
`security`, `breaking-change`, `needs-triage`, and one per gate: `F1` … `F5`.

## Review expectations

- One coherent change per PR, with tests for changed behaviour.
- Changes to `internal/evidence`, `internal/policy`, `internal/runner` or
  `docs/spec/` need a maintainer who did not write them.
- A change to the evidence format needs a spec change in the same PR.

## Workflows

Third-party actions are pinned to a commit, with the version in a comment;
Dependabot proposes updates. Workflows get read-only permissions unless a
job states otherwise.

## Releasing

Follow [RELEASE_RUNBOOK.md](RELEASE_RUNBOOK.md).
