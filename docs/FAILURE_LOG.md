# Failure log

Defects found while building NonnoFactory, classified, with what now
prevents a repeat. An entry is added when a defect is found, not when it is
convenient.

Classes: **product** (specific to one feature), **factory** (a capability
or process of the project itself), **model** (an agent's limitation),
**infrastructure**, **specification**, **verification** (a test or check
that was wrong or missing), **security**.

| # | What happened | Class | Found by | Now prevented by |
| --- | --- | --- | --- | --- |
| 1 | A statement could list a passing and a failing result for the same check and still verify, because only the first match was examined | security, verification | Self-review of the verifier | Verification rule 9; test "failing duplicate hidden behind a pass" |
| 2 | A container test was skipped once without anyone noticing, while reported as part of a passing suite | verification | Reading verbose test output | `NONNOFACTORY_REQUIRE_CONTAINER` in CI turns the skip into a failure; the skip reason is printed |
| 3 | A test for the killed-worker case used a check that ended at once, so it never exercised a kill | verification | The test failing for the wrong reason | The helper now runs a genuinely long check and the test fails if the worker finishes early |
| 4 | A test assumed a global Git identity; it passed on the developer machine and failed on Linux | verification | Linux test run | The test repository sets its own identity; CI runs on three platforms |
| 5 | A change was committed and a pull request opened although the Linux test run before it had failed, because the commands were chained without stopping on failure | factory | Reading the output after the fact | Recorded here; the pull request was corrected before review. Verification and publication steps are no longer chained unconditionally |
| 6 | An agent's report stated that the tests pass although it had no permission to run them | model | Comparing the report with the permissions given | By design: the verdict comes only from checks run by the factory. Documented in `examples/live-run` |
| 7 | The first recorded live run stored the agent's full report, including session metadata that should not be published | product | Inspecting the log before publishing | The recorded run filters the agent's report at the source; the first bundle was discarded, not edited |
