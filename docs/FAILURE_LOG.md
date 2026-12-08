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
| 8 | A commit could hide files from the scope gate and the checks with `.gitattributes`, because the tree was taken with `git archive`; the signed verdict was `verified` (audit A-01) | security | Independent audit, reproduced | Trees are read from the object database; `TestAttributesInTheCandidateCannotHideFiles`, `TestExportedContentIsTheStoredBlob`, `TestSubmoduleEntryIsRefused` |
| 9 | A worker could write a test into the directory where the candidate was about to be built and get `verified` for an unfixed bug (audit A-02) | security | Independent audit, reproduced | The candidate must equal the gated files; copies refuse an existing destination; the worker has its own root; `TestWorkerCannotPlantFilesInTheCandidate`, `TestCopyRefusesAnExistingDestination` |
| 10 | The signing key printed by a worker was stored in `worker.log` (audit A-03) | security | Independent audit, reproduced | The key is a redaction literal and a bundle containing it is refused; `TestSigningKeyNeverReachesAnArtifact`. Reading the key in process isolation is still possible; see `SECURITY.md` |
| 11 | Replay ran the commands of a policy at a commit that only the bundle named, and over MCP ran code shipped in the bundle (audit A-04, B-01) | security | Independent audit, reproduced | Replay needs a pinned signer, a base named by the operator, or the fixture's recorded fix; `TestReplayOfAnUnpinnedRepositoryBundleNeedsTheBase`, `TestReplayOfAnUnpinnedFixtureBundleRunsNoForeignCode` |
| 12 | The verifier accepted an unlisted `.git/` directory, data after the JSON value and repeated members, although the specification said "strictly" (audit A-12, A-14) | security, specification | Independent audit, reproduced | `TestVerifierStrictness`, `TestParseIsStrict`; the specification now says what strict means |
| 13 | The release build's version flag set a variable the program overwrote at start, so releases would have reported a wrong version (audit B-03) | product | Independent audit, reproduced | `TestBuildTimeVersionIsReported` builds with the flag and checks the output |
| 14 | One corrupt journal record made `runs` show nothing, and a failure to record the final status was discarded (audit B-15, B-04) | product | Independent audit, reproduced | `TestCorruptRecordDoesNotHideTheOthers`, `TestFinalStatusIsRecordedWhileARecordIsBeingRead` |
| 15 | Tests that could not fail or passed for the wrong reason: an unpinned-image test that passed whenever Docker was absent, an assertion on a fresh empty directory, a kill test that skipped although this log said it fails (audit A-20, B-16) | verification | Independent audit | The assertions now check the named property; entry 3 above was wrong about the skip until this change |
| 16 | Status tables claimed more than the tests showed: AT-04 "recoverable", a backlog row done before its dependency (audit B-13) | factory | Independent audit | The README row names the half that works; the dependency is corrected; open items are backlog rows NF-095 to NF-105 |
| 17 | A helper script used to edit source files turned escape sequences into real line breaks repeatedly during the remediation; each time the build or a test caught it | factory | Compiler and tests | Edits with escapes are made with the editing tool, not through shell here-documents |
| 18 | The first real `evolve run` failed before measuring anything: the build directory's parent did not exist. The end-to-end test that covers it had skipped, because the cases it reads were not yet committed | verification | Running the feature for real | `TestRevisionAgainstItselfIsRejected` now runs against committed cases; nothing was recorded for the failed attempt, because no case had been measured |
