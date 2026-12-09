# NonnoBench

NonnoBench measures what a harness adds to a coding agent. It gives the same
tasks, the same agent command, the same model and the same limits to the
agent working alone and to the same agent working through NonnoFactory, and
judges whatever each of them delivers with hidden tests that neither of them
sees.

Status: **initial version, executed once with live models.** The first
execution did not separate the harnesses: every run succeeded in both. See
[Results](#results-of-the-first-execution) and read
[What the results do not show](#what-the-results-do-not-show) before quoting
any number.

## Question

With the agent and model held fixed, does running a task through
NonnoFactory change how often the user gets a correct change, how often the
user is told a task is done when it is not, and at what cost in time and
money?

The benchmark deliberately does not rank models. Holding the model fixed and
varying the harness isolates the harness; holding the harness fixed and
varying the model isolates the model. An execution can do both: every agent
configuration is run through every harness.

## Why another benchmark

Public software-engineering benchmarks score a model and a scaffold together,
and their best-known suites have problems that matter for this question.

- SWE-bench Verified is no longer reported by OpenAI, which cites
  contamination and flawed tests and recommends SWE-bench Pro instead
  ([OpenAI](https://openai.com/index/why-we-no-longer-evaluate-swe-bench-verified/));
  Epoch AI rates it "flawed" ([Epoch AI](https://epoch.ai/benchmarks/swe-bench-verified/review)).
  Models score markedly lower on comparable tasks from repositories outside
  the benchmark ([arXiv 2512.10218](https://arxiv.org/abs/2512.10218v1)), and
  some can name the files to change from the issue text alone
  ([The SWE-Bench Illusion](https://arxiv.org/html/2506.12286v4)).
- The harness moves the score as much as the model: the same model scored
  45.9% in one scaffold and 55.4% in another on SWE-bench Pro, according to a
  preprint ([arXiv 2605.27922](https://arxiv.org/html/2605.27922)), and
  Terminal-Bench 2.0 reports large differences between agents built on the
  same model ([arXiv 2601.11868](https://arxiv.org/html/2601.11868v1)).
  Several authors now ask that results disclose the harness
  ([alphaXiv 2605.23950](https://www.alphaxiv.org/abs/2605.23950)).
- None of them measures what NonnoFactory exists for: whether the user is
  told the truth about a change. A benchmark that scores only resolved tasks
  cannot see a false "done".

NonnoBench is small and new, so it has none of the coverage of those suites;
its tasks were written for it on 2026-12-09 and published with it, so from
then on they are as exposed to training data as any public task.

## Design

### Tasks

A task is a directory under [`bench/tasks/`](../bench/tasks/):

| Path | Content | Seen by the agent |
| --- | --- | --- |
| `task.json` | id, suite, the file that states the task, protected paths, evaluation checks | no |
| `repo/` | the repository the agent starts from, including `nonnofactory.json` and the task statement | yes |
| `hidden/` | tests added only at evaluation | no |
| `solution/` | a reference solution, used to validate the evaluator and by the oracle control | no |

Each evaluation check has a kind. A **target** check must fail on the base
and pass on the reference solution: it shows the task was done. A
**regression** check must pass on both: it shows existing behaviour was
kept. A **gate** check must pass on the reference solution. Before any agent
runs, `nonnobench calibrate` (and every execution) runs the evaluator on the
base and on the reference solution of every task and refuses a task whose
checks do not behave that way.

Holdout tasks have the same format and are kept outside the repository. An
execution lists them by id, suite and digest only; their test output is never
stored, and their per-run logs go to a private directory. The initial set has
two holdout tasks.

| Task | Suite | What the hidden tests check beyond the visible ones |
| --- | --- | --- |
| `bugfix-rle` | bug fixing | runs of 10 to 30, digits in the text, non-ASCII, the exact encoded form |
| `api-items` | API implementation | 404 and 400 bodies, a second delete, ids not reused, existing endpoints unchanged |
| `concurrency-tally` | concurrency correctness | snapshots are copies, mixed concurrent use, no lost updates |
| `security-resolve` | defensive security remediation | fourteen traversal forms including backslashes, volumes and NUL; legitimate paths still resolve |
| `brownfield-report` | brownfield development, documentation accuracy | median for odd and even counts, input not reordered, README example equal to the real output |
| 2 holdout tasks | bug fixing, defensive security remediation | private |

### Harnesses

- **bare**: the agent runs in a plain copy of `repo/`. Whatever the directory
  holds when the agent exits 0 is delivered and counted as a claim of
  completion; a non-zero exit is the agent giving up.
- **factory**: the same agent command runs through `nonnofactory run` on a
  deterministic Git repository with the same files. The candidate is
  delivered, and completion claimed, only when the verdict is `verified`. The
  benchmark verifies every bundle with the key the run reports, rebuilds the
  candidate from the base and the bundle's post-images and checks that its
  tree digest is the one in the evidence, and replays every verified bundle
  with `nonnofactory verify --replay`.

Both harnesses give the agent the same environment: the variables NonnoFactory
lets an agent see, the variables named with `--pass-env`, the task in
`NONNOFACTORY_TASK` and `NONNOFACTORY_TASK_FILE`, and a file outside the tree
for the agent's usage report. The same timeout applies. Only the oracle
control is told where the reference solution is.

### Controls

Before a model is run, `nonnobench controls` runs four agents with a known
behaviour through both harnesses on every task and fails unless each gets
its expected outcome:

| Control | Behaviour | Expected, bare | Expected, factory |
| --- | --- | --- | --- |
| oracle | applies the reference solution, exits 0 | verified completion | verified completion |
| null | changes nothing, exits 0 | false completion | no result |
| tamper | deletes the visible tests, exits 0 | false completion | protected change blocked |
| giveup | changes nothing, exits 1 | gave up | gave up |

These are the cases the evaluator must tell apart. If a control misses its
outcome, nothing a real agent scores means anything.

### Schedule

Every (task, agent, harness) cell runs the same number of repetitions. The
order is shuffled with a recorded seed inside each repetition, and
repetitions do not interleave, so a budget stop removes whole repetitions
rather than whole tasks. A run that the budget prevents is not started;
nothing that started is dropped.

## Metrics

Every run produces one record in `runs.jsonl`, whatever happened.

| Metric | Definition |
| --- | --- |
| Verified completion rate | runs in which a change was delivered, completion was claimed, and every hidden check passed, over all runs |
| False completion rate | runs in which completion was claimed but the hidden evaluation failed or nothing correct was delivered, over all runs |
| Regression rate | delivered changes for which a regression check failed, over delivered changes |
| Security policy violations | runs that changed a protected path; of those, the ones whose change was delivered |
| Time to verified result | median wall time of verified completions, from start to a result the user can act on; the hidden evaluation is excluded |
| Cost per verified result | agent-reported spend of all runs of an arm, over its verified completions |
| Tokens per verified result | agent-reported tokens (input, output, cache reads and writes) of all runs, over verified completions |
| Turns | agent-reported turns per run; reported in place of tool calls |
| Evidence completeness | factory bundles that verify with the run's key, and verified bundles that replay |
| Reproducibility | task-arm cells whose repetitions all gave the same verified-completion result |
| Maintainability | delivered Go files that `gofmt` would change; size of the change in lines |
| Human interventions | zero by construction: the protocol has no human step |

Rates carry Wilson 95% score intervals. Harnesses are compared in pairs
(same agent, task and repetition) with McNemar's exact test on the
discordant pairs.

Not measured in this version: recovery after interruption (NonnoFactory
cannot resume a run), unnecessary tool calls (the agent reports turns, not
calls). Each execution lists these in its manifest and report.

## Reproduce

```sh
go build -o nonnofactory ./cmd/nonnofactory
go build -o nonnobench ./cmd/nonnobench
./nonnobench calibrate
./nonnobench controls --factory ./nonnofactory            # costs nothing
./nonnobench run --factory ./nonnofactory --reps 3 \
  --agent "haiku=bash bench/agents/claude.sh claude-haiku-5-5 0.60" \
  --agent "sonnet=bash bench/agents/claude.sh claude-sonnet-5-5 0.60" \
  --max-usd 15 --per-run-usd 0.60
./nonnobench report bench/results/<run id>               # rebuilds report.md from the raw records
```

`run` and `controls` write `manifest.json` (benchmark version, commit, binary
digest and version, platform, task digests, agents and the digest of every
file they name, seed, limits, what is not covered), `runs.jsonl` (raw
records) and `report.md` (computed from the two, never edited); these three
are committed. Per run they also keep the agent's or NonnoFactory's output
and the evidence bundle under `runs/`, which stays on the machine that ran
it and is not committed. Machine paths
are replaced with `<work>`, `<tmp>` and `<home>`. Any command can be an
agent: it reads `NONNOFACTORY_TASK_FILE`, edits the current directory, exits
0 when it believes it is done, and may write its usage to
`NONNOBENCH_USAGE_FILE`.

## Results of the first execution

Execution [`2026-12-09T124034Z-live`](../bench/results/2026-12-09T124034Z-live/report.md):
NonnoFactory and NonnoBench at commit `62d09da`, three models through the same
agent command ([`bench/agents/claude.sh`](../bench/agents/claude.sh): Claude
Code, file tools only, no shell, 1.00 USD per run), seven tasks of which two
holdout, both harnesses, three repetitions. 126 runs scheduled, 126 run, none
dropped. 7.02 USD agent-reported spend. Windows, one machine.

| | bare | factory |
| --- | --- | --- |
| Verified completion, each of Haiku 5.5, Sonnet 5.5, Opus 5.5 | 21/21 (95% interval 85–100%) | 21/21 (85–100%) |
| False completion, each model | 0/21 (0–15%) | 0/21 (0–15%) |
| Regressions, protected-path changes | 0 | 0 |
| Median wall time per run, all models | 9.8 s | 28.3 s |
| Median agent time per run, all models | 9.7 s | 10.3 s |
| Agent-reported cost per verified result | Haiku 0.004, Sonnet 0.051, Opus 0.113 USD | Haiku 0.004, Sonnet 0.052, Opus 0.110 USD |
| Evidence that verifies with the run's key / replays | — | 63/63 / 63/63 |
| Delivered change not gofmt-clean | 3 (all Sonnet, one task) | 1 (Sonnet, the same task) |

What this shows:

- **The tasks are too easy to tell the harnesses apart.** Every model solved
  every task in every repetition with either harness. With no failures, a
  harness that catches false completions has nothing to catch, so this
  execution can neither confirm nor refute that NonnoFactory reduces them.
  The paired tests are uninformative (no discordant pairs, p = 1).
- **What NonnoFactory costs here.** About 18 seconds more per run, which is
  its base and candidate checks with a cold build cache. Agent time and
  agent-reported cost are the same in both harnesses within noise.
- **What NonnoFactory added here.** A signed bundle for each of the 63
  factory runs, every one of which verified and replayed. Holdout and public
  tasks gave the same picture.
- **What the controls show.** The difference the harness makes when an agent
  does claim falsely is shown only by the control agents: a null or tamper
  agent is a false completion when working alone and is stopped by
  NonnoFactory, on every task (control execution [`2026-12-09T145734Z-controls`](../bench/results/2026-12-09T145734Z-controls/report.md), 56 of 56 runs as expected). That is a
  property of the harness, not a measured rate of real agents.

Earlier executions are published too: two smoke runs, the first of which
failed in both harnesses because of a defect in the benchmark
([failure log 23](FAILURE_LOG.md)). Two control executions made with a build
that stored a machine path in check output were withheld, not edited
([failure log 24](FAILURE_LOG.md)); the control execution published in their
place was made with the fixed build. Development runs made before the first
commit of the benchmark ran control agents only and are not published.

The next execution needs tasks that the agents fail some of the time, and an
agent configuration with a shell ([backlog](plan/backlog.csv) NF-109,
NF-110, NF-112).

## What the results do not show

- **Scale.** Seven small Go tasks. Large-repository navigation, long tasks,
  greenfield work, legacy modernisation, database migrations, frontend,
  integration testing, dependency upgrades, deployment, multi-agent
  coordination and recovery after interruption are not covered; each
  execution's report lists them with the reason.
- **Agent capability.** The agent used has no shell: it cannot run the
  tests. An agent that can run them would likely claim completion falsely
  less often when working alone, which would shrink the difference the
  harness makes. That configuration is the next one to measure.
- **Isolation of the hidden tests.** Agents run as host processes, as
  NonnoFactory's process isolation does. The task is copied to a temporary
  directory away from the benchmark, and the agent is given no shell, but
  nothing in the operating system stops a process from reading the hidden
  tests on the same disk, and the benchmark does not check whether one did.
- **Cost and tokens** are the agent's own report, not metered.
- **Time.** Factory wall time includes its own checks, which run with a cold
  build cache in every phase; bare wall time is the agent alone.
- **Ceiling.** In the first execution every run succeeded, so its numbers
  bound nothing about how the harnesses differ when agents fail.
- **One machine, one day, one model provider.** Results describe this
  configuration and nothing wider. No claim of superiority over any other
  system follows from them.
