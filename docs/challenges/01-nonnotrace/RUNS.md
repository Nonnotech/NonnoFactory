# Factory runs

Every `nonnofactory run` made for the challenge, in order, including the
ones that failed. Commands are run from the NonnoTrace repository with the
binary built from NonnoFactory commit `796054d`. The agent is
`tools/agent.sh` (Claude Code, headless) with the model and per-run cap
shown.

| # | Task | Model, cap | Outcome | Agent time | Cost (agent-reported) | Notes |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | 01-discovery | claude-opus-5-5, 8 USD | no bundle: the agent command exited 2 | 12 min 12 s | unknown: the report was lost | The operator's wrapper `tools/agent.sh` passed `-<path>` to python (a lost space, from an editing tool trimming trailing whitespace). Reproduced at no cost with a stub `claude`, fixed in NonnoTrace commit 2. The factory kept nothing of the run: gap FG-01 |
| 2 | 01-discovery | claude-opus-5-5, 8 USD | verified; applied as `ec9f7a8` | 9 min 40 s | 2.04 USD, 16 turns | 61 requirements, 28 threats, 22 plan tasks. Reviewed by the operator before applying |
| 3 | 02-case-store (TASK-001–007) | claude-opus-5-5, 12 USD | verified; applied as `733a544` | 11 min 6 s | 3.26 USD, 62 turns | Canonical JSON, signed hash-chained custody log, signed manifest, crash points, recovery, verify-case |
| 4 | 03-report (TASK-008–012, 014, 019) | claude-opus-5-5, 15 USD | no bundle: the agent command exited 1 | 13 min 27 s | 3.83 USD, 60 turns | The Claude account hit its monthly spend limit mid-run. The factory discarded the worker tree and every change in it: gap FG-01 again |
| 5 | 03-report (same task, same command) | claude-opus-5-5, 15 USD | verified; replayed by the operator; applied as `0db3a8f` | 22 min 55 s | 6.90 USD, 130 turns | Header and MIME parsers, isolated worker process, signed reports, verify-report. DKIM is reported `unverifiable` until stage 4, as planned |
| 6 | 04-dkim (TASK-013) | claude-opus-5-5, 15 USD | verified; replayed by the operator; applied as `ab4369b` | 7 min 55 s | 2.28 USD, 54 turns | Offline RFC 6376 verifier, rsa-sha256 only, both canonicalisations; keys only from `--keys` |
| 7 | 05-attachments (TASK-015–018) | claude-opus-5-5, 15 USD | verified; replayed by the operator; applied as `494ec8f` | 12 min 7 s | 3.93 USD, 106 turns | PDF, OOXML (own bounded ZIP reader) and image metadata; `match` |
