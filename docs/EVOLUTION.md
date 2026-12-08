# Measuring changes to NonnoFactory itself

NonnoFactory judges changes to other people's code by checks it does not
let the change choose. `nonnofactory evolve` applies the same rule to
changes to NonnoFactory: a new revision of the tool counts as better only
when it is measured to be better, on cases it did not choose, by an
evaluator it did not change, and only a person can promote it.

This document describes what exists, how to use it, and what it does not do.

## The cycle

| Stage | What happens | Where |
| --- | --- | --- |
| Observe, classify | A defect is found and recorded with its class | [FAILURE_LOG.md](FAILURE_LOG.md), [audit/](audit/) |
| Reproduce | The defect becomes a case with a known right answer, which fails on the current tool | `evolution/corpus/regression.json` |
| Hypothesize | The experiment states, before measuring, what the candidate is expected to improve | `--hypothesis`, required |
| Experiment | Both revisions are built from Git in private directories and run through every case, repeatedly if asked, within a time budget | `nonnofactory evolve run` |
| Evaluate | A fixed rule turns the measurements into a decision | `Decide` in `internal/evolve` |
| Review, approve | A person reads the record and approves it, at a terminal | `nonnofactory evolve approve` |
| Promote | The candidate is merged through the normal pull request process, with its experiment id | Git, not this tool |
| Monitor, roll back | A promoted candidate that misbehaves is withdrawn; the ledger names the baseline to return to | `nonnofactory evolve rollback` |

## Running an experiment

```sh
nonnofactory evolve run \
  --baseline main --candidate my-branch \
  --hypothesis "My change makes attest reject X" \
  --repeat 3 --budget 30m
```

The cases and the policy are read from `--corpus-rev`, by default the
baseline. To measure a candidate against cases that were added after the
baseline, name the revision that holds them. They are never read from the
candidate.

`--holdout FILE` adds cases kept outside the repository. The record stores
the file's digest, not its content, so the cases can stay unseen by whoever
writes the next candidate, and the same file can be shown later to prove
what was run.

The exit status is 0 only for the decision `eligible`.

## The decision

The policy, `evolution/policy.json`, is versioned and read from the same
revision as the cases. In order:

1. **escalate** if the candidate changes any protected path: the evaluator
   (`internal/evolve/`), the cases or the policy. Its measurements cannot
   decide its own promotion. A person may still approve it, with
   `--accept-escalation` and a note saying why.
2. **inconclusive** if the budget ran out before every case was measured.
3. **rejected** if any case passes on the baseline and fails on the
   candidate, if any case gave different results on repeated runs of
   either revision, or if the candidate is slower than the policy allows on
   the cases both pass.
4. **rejected** if the candidate passes fewer new cases than the policy
   requires: an unchanged result is not an improvement.
5. **eligible** otherwise.

A case passes only if it passes on every repeated run. Runtime is the mean
wall-clock time of a case, which includes building and running Go tests:
it is a coarse measure and only meant to catch large slowdowns.

## The ledger

`evolution/ledger.jsonl` holds one signed line per experiment, approval and
rollback. Each line names the SHA-256 of the line before it. Removing,
editing or reordering any entry breaks the chain from that point; `evolve
log` then refuses to read the ledger and `evolve run` refuses to extend it.
Rejected and inconclusive experiments are recorded like the others.

The ledger is committed to the repository. Removing the last entries leaves
a shorter chain that is still valid on its own; that removal is visible
only in Git history, which branch protection keeps.

## Approval

`evolve approve` works only when its standard input is a terminal, and the
experiment id must be typed to confirm. An agent, a script or a pipeline
has no terminal and is refused before anything is read or written. Only an
`eligible` experiment, or an `escalate`d one with an explicit reason, can
be approved; a rejected one cannot.

Approval records a decision. It does not merge, tag or deploy anything.

## Recorded experiments

`nonnofactory evolve log` lists them with every measurement. The first two:

| Id | Baseline → candidate | Result | Decision |
| --- | --- | --- | --- |
| EXP-0001 | `10759b8` (before the audit) → `b419867` (after the remediation), two runs per case | 13 cases: baseline passes 7, candidate 13; 6 improved, none regressed or flaky; runtime ×1.06 | eligible; not approved |
| EXP-0002 | the same pair reversed, as a negative control, one run per case | candidate passes 7 of 13; 6 regressed | rejected, with each failing step named |

EXP-0002 is faster (×0.89) and still rejected: the rule does not trade
correctness for speed. EXP-0001 was measured after the remediation had been
merged, so it confirms that change rather than gating it, and the regression
cases were written by the same author as the change. Its holdout file
(three cases) was written after the candidate, by the same author. Both
experiments ran on Windows 11 (amd64).

## Components asked for, and what stands behind each

| Component | Exists as | Not done |
| --- | --- | --- |
| Failure intelligence | `docs/FAILURE_LOG.md` (classified defects) and `docs/audit/` | No automatic analysis of runs: plans, token use, tool calls, context size are not recorded by any run today |
| Capability gap registry | Backlog rows in `docs/plan/backlog.csv`; a case names its gap with `gap` | No link from a gap to the experiments that closed it beyond that field |
| Experiment registry | The ledger | — |
| Candidate workspaces | Each revision is exported from Git into a private temporary directory and built there; each case runs in its own temporary directory | Cases run as host processes, not in containers |
| Baseline version registry | Every record names baseline and candidate by full commit id | No list of "current promoted baseline" other than `main` |
| Regression corpus | `evolution/corpus/regression.json`, protected | Ten cases, all about evidence integrity and scope; none about agent quality |
| Independent evaluator | `internal/evolve`, built into the binary that runs the experiment, protected from the candidate | It runs from the operator's checkout: an operator who edits it is trusted |
| Budget manager | `--budget` stops the experiment; the record says it is incomplete | No spending budget, because no case calls a model |
| Promotion policy engine | `evolution/policy.json` and `Decide` | One rule set; no per-gap criteria |
| Rollback engine | `evolve rollback` records the withdrawal and prints the baseline | Restoring the code is done in Git by a person |
| Evolution history | `evolve log` | — |
| Human governance | Terminal-only approval; pull request review; branch protection | Approval does not check who the person is beyond the name they give |

## Limits

- **The evaluator is as trustworthy as the machine and the key.** The
  ledger is signed with the machine's signing key, which, as `SECURITY.md`
  explains, any code run in process isolation under the same account can
  read. The cases themselves run the tool under test as a host process.
- **The holdout is only as independent as its author.** If the person or
  agent who writes the candidate also writes the holdout, the holdout
  protects against overfitting to the regression cases, not against shared
  blind spots.
- **Repeats are not statistics.** Running a case three times detects
  obvious flakiness. It does not establish a failure rate, and the record
  does not claim one.
- **Nothing here learns on its own.** The tool measures and records. Which
  change to try next is decided by a person or by an agent the person
  directs, and goes through the same review as any other change.
