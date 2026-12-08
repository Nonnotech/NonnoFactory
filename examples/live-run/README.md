# A recorded run with a live model

This directory holds the evidence of one real run: a coding agent backed by
a live model was given a task, changed the code, and NonnoFactory judged the
result. Nothing here is fixture data. You can verify it and replay it.

## What happened

| | |
| --- | --- |
| Repository | The demo repository from `nonnofactory demo-repo`, commit `84a8a4c9681e36e7885201c0ace1b70df10cc187` |
| Task | `ISSUE.md` in that repository |
| Agent command | [`agent.sh`](agent.sh): Claude Code, allowed to read and edit files only, spend capped at 0.50 USD |
| Model, as reported by the agent | `claude-fable-5-2` |
| Agent wall time, measured by NonnoFactory | 22.5 s |
| Cost, as reported by the agent | 0.33 USD |
| Base check | `go test` failed (exit 1) |
| Candidate check | `go test` passed |
| Verdict | verified, with regression proof |
| Isolation of the checks | process |
| Platform | windows/amd64 |
| Signing key | `sha256:d1a0e5cd2ebc33fc04f51d3adffecb341a8c684c54d4171a1a098d7a3fc13cea` |

The cost and the model name come from the agent's own report in
`worker.log`. NonnoFactory did not measure them and does not vouch for them.

## Why the agent's word is not the evidence

The agent's report ends with "`go test ./...` passes". The agent was not
given permission to run commands. In an earlier attempt at the same task its
report said the opposite: that it could not run the tests and the fix was
untested. Neither sentence matters. The verdict comes from the check that
NonnoFactory ran itself, on a frozen copy of the candidate, with the command
from the policy of the base commit.

## Verify it

```sh
nonnofactory verify examples/live-run/testdata/evidence \
  --trusted-key sha256:d1a0e5cd2ebc33fc04f51d3adffecb341a8c684c54d4171a1a098d7a3fc13cea
```

## Replay it from scratch

The demo repository is deterministic, so you can rebuild the exact base
commit and re-run the checks on the candidate yourself:

```sh
nonnofactory demo-repo /tmp/slug-demo
nonnofactory verify examples/live-run/testdata/evidence \
  --trusted-key sha256:d1a0e5cd2ebc33fc04f51d3adffecb341a8c684c54d4171a1a098d7a3fc13cea \
  --replay --repo /tmp/slug-demo
```

The test suite does this on every platform in CI.

## Do your own run

```sh
nonnofactory demo-repo /tmp/slug-demo
cd /tmp/slug-demo
nonnofactory run --task-file ISSUE.md -- bash /path/to/examples/live-run/agent.sh
```

Any command works in place of `agent.sh`. A different model, or the same
model on another day, will write a different fix; the evidence will tell you
whether it holds. `agent.sh` needs `claude`, `bash` and `python` on `PATH`
and spends real money.

## What this run does not show

One task, one small repository, one model, one attempt that succeeded. It
shows that the flow works with a live model. It says nothing about how often
an agent succeeds; that is what the [benchmark protocol](../../docs/BENCHMARK.md)
is for, and no benchmark has been run.
