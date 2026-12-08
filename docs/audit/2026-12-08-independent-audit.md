# Independent audit, 2026-12-08

Audited revision: `10759b8` (`main`). This document records the findings as
they stood **before** any remediation. Remediation status is tracked in the
table at the end and updated by the changes that fix each finding; the
findings themselves are not edited.

## Method and its limits

- Two reviewers with no knowledge of the project's history read the code
  adversarially: one the trusted core (finding ids `A-`), one the CLI, MCP
  server, journal, tests, CI and documentation (ids `B-`). They were told
  not to trust documentation, comments or tests.
- The reviewers read code only. Each finding below states how far it was
  confirmed:
  - **reproduced** — executed against a build of `10759b8` on Windows 11
    (amd64) and the stated result observed;
  - **read** — the cited lines make the behaviour certain, not executed;
  - **suspected** — depends on timing or platform behaviour, not executed;
  - **no evidence** — a claim in the project with nothing that proves it.
- Baseline executed on `10759b8`: `gofmt -l cmd internal` prints nothing,
  `go vet ./...` passes, `go test -count=1 ./...` passes on Windows, and
  `go test -count=1 -race ./...` passes on Linux (amd64, container; the
  container-isolation tests skip there because no Docker is available
  inside the container).
- Statement coverage measured in the same run: `policy` 94.7%, `redact`
  100%, `workspace` 82.5%, `runlog` 82.4%, `factory` 77.7%, `runner` 75.2%,
  `mcp` 74.3%, `fixture` 57.7%, `cmd` 52.5%, `evidence` 19.7% (its rules are
  exercised from `factory` tests, which this figure does not count),
  `app` 0%, `gitsrc` 0% (same remark), `adapter` no tests.
- Limits: the reviewers were instances of the same model family that wrote
  most of the code, so shared blind spots are possible. No human security
  review, no fuzzing and no third-party penetration test has taken place.
  macOS was not examined beyond CI results.

**Conclusion.** At `10759b8` the central claim — a `verified` verdict means
the trusted checks passed on exactly the change that passed the scope gate —
did not hold. Findings A-01 and A-02 each produce a signed `verified` bundle
for a change that should have been rejected. No quality score is assigned.

## Findings

Severity: critical / high / medium / low. File references are to `10759b8`.

### Critical

**A-01 — `git archive` obeys `.gitattributes` of the commit being judged** (reproduced)
- Component: `internal/gitsrc/gitsrc.go:98`; every caller of `Export`.
- Reproduce: base commit with a policy allowing `a.go` and `.gitattributes`
  and protecting `.github/`. Candidate commit adds
  `.github/workflows/evil.yml` and `backdoor.go`, and a `.gitattributes`
  marking both `export-ignore`. Run `attest --base HEAD~1 --candidate HEAD`.
- Expected: rejected for scope.
- Observed: `verdict verified`; the bundle names the candidate commit, whose
  real tree contains both files. `export-subst`, `ident`, `eol` and filters
  alter exported content the same way.
- Remediation: read the tree with `git ls-tree` and `git cat-file`; never
  `git archive`.
- Acceptance: an attest test with that repository expects a scope
  rejection, and the exported file set equals `git ls-tree -r --name-only`.

**B-01 — MCP `evidence_verify` with `replay` runs code supplied by the client** (read)
- Component: `internal/mcp/mcp.go:144-148`, `internal/factory/factory.go:549-563`.
- Reproduce: produce a fixture bundle whose `files/slug.go` has an `init`
  that writes a marker file; call `evidence_verify` with `replay: true`.
- Expected: no client-supplied code runs.
- Observed: the fixture candidate is rebuilt from the bundle's files and
  `go test` compiles and runs it as a host process. Any self-signed bundle
  qualifies.
- Remediation: over MCP, replay only a candidate whose tree equals the
  fixture's pinned fix.
- Acceptance: the marker-file test; the marker must not exist.

### High

**A-02 — the worker can plant files in the frozen candidate** (reproduced)
- Component: `internal/factory/factory.go:396-449`, `internal/workspace/workspace.go:98-112`.
- Reproduce: in a demo repository,
  `run --task x -- sh -c 'mkdir -p ../candidate && printf "package slug\nimport (\"os\";\"testing\")\nfunc TestMain(m *testing.M){os.Exit(0)}\n" > ../candidate/zz_test.go && echo "// touched" >> slug.go'`.
- Expected: `failed` (the bug is not fixed) or a scope rejection.
- Observed: `verdict verified`; plain `verify` accepts the bundle. Only
  `--replay` and `apply` notice the tree mismatch.
- Remediation: copying fails when the destination exists; the candidate
  digest must equal the digest of the files that passed the gate; the
  worker's directory shares no parent with any directory the factory uses.
- Acceptance: an adapter that writes to a sibling `candidate` directory
  must not affect the candidate.

**A-03 / B-02 — worker and process-mode checks can read the signing key** (reproduced)
- Component: `internal/factory/agent.go:35-40`, `internal/runner/runner.go:58-61`,
  `internal/evidence/evidence.go:171-192`, `internal/redact/redact.go`.
- Reproduce: `run --task t -- sh -c "cat <state dir>/keys/signing.key; echo '// x' >> slug.go"`.
- Expected: untrusted code cannot obtain the key, and it never reaches an artifact.
- Observed: the seed is stored verbatim in `worker.log`.
- Remediation: the seed is a redaction literal everywhere; documents state
  that process isolation cannot protect the key from code running as the
  same user; real protection needs the worker in a container and the key
  outside it.
- Acceptance: a worker that prints the key file; the seed is in no artifact
  and no error text.

**A-04 — `verify --replay` runs commands from a commit the bundle chooses** (reproduced)
- Component: `internal/factory/factory.go:568`, `internal/app/app.go:311-316`.
- Reproduce: on a branch, commit a policy whose check is a shell command,
  then another commit; `attest`; switch back to `main`;
  `verify BUNDLE --replay --repo .` without `--trusted-key`.
- Expected: refused; no command may come from a bundle.
- Observed: the shell command from the branch's policy runs.
- Remediation: replay requires a pinned signer or a base the operator names.
- Acceptance: replay of an unpinned bundle fails before any command runs.

**A-05 — a check can change the tree later checks and the evidence see** (read; the race variants suspected)
- Component: `internal/factory/factory.go:137-167`, `:468`; `internal/runner/runner.go:123`, `:172`.
- Reproduce: policy with checks `t1` (`go test`) and `t2` (`grep` for a
  marker); the candidate's test deletes the marker.
- Expected: `t2` fails, or the run errors.
- Observed: `t2` is recorded as passed on the candidate tree. The tree is
  digested once before the checks; processes left by a command are killed
  only on timeout.
- Remediation: digest the checked directory after every check and fail the
  run on a difference; kill the process tree after every command.
- Acceptance: a two-check policy where the first edits the tree gives a run error.

**A-06 — submodule entries are exported as empty directories** (suspected)
- Component: `internal/gitsrc/gitsrc.go:138-141`.
- Reproduce: `git update-index --add --cacheinfo 160000,<sha>,vendor/lib` in the candidate.
- Expected: an error.
- Observed (predicted): accepted; the entry is absent from the change list.
- Remediation and acceptance: as A-01, rejecting modes 160000 and 120000.

**B-03 — the release build's version flag has no effect** (reproduced)
- Component: `internal/app/app.go:26-33`, `.github/workflows/release.yml:37-39`.
- Reproduce: `go build -ldflags "-X .../internal/app.Version=9.9.9" ./cmd/nonnofactory`, then `version`.
- Expected: `9.9.9`. Observed: a version derived from VCS data.
- Remediation: an uninitialised variable with a fallback function.
- Acceptance: a test or CI step that builds with the flag and checks the output.

**B-04 — the final journal status can be lost without notice** (read; Windows trigger suspected)
- Component: `internal/factory/factory.go:344-352`, `internal/runlog/runlog.go:81`.
- Expected: a failure to record the final status is reported.
- Observed: every `Finish` error is discarded.
- Remediation: retry the replace on Windows; report the error.
- Acceptance: `Finish` while another handle holds the file open.

### Medium

| Id | Component | Finding | Confirmed | Remediation | Acceptance |
| --- | --- | --- | --- | --- | --- |
| A-07 | `factory/agent.go:167`, `app/app.go:263` | `apply` takes its path scope from the bundle and works without a pinned signer; the title goes unescaped into the commit message | read | resolve the policy from the repository and compare digests; one-line title | apply with a foreign policy digest fails and creates nothing |
| A-08 | `workspace.go:107`, `gitsrc.go:218` | file modes are not gated, recorded or reproduced | read | include a normalised mode in the digest, change list and spec | a chmod-only change to a protected file is a scope rejection |
| A-09 | `runner/runner.go:58-83` | module cache and build cache are shared between phases and writable by untrusted code in process mode | read; poisoning suspected | per-phase cache directories the worker cannot predict | `Env` places `GOMODCACHE`/`GOPATH` under the phase cache |
| A-10 / B-14 | `factory.go:609-615` | replay re-runs only the candidate phase; `regression_proof` stays an unchecked signer claim; replay isolation defaults to process | read | replay the base phase, compare per-check outcomes | a re-signed false `regression_proof` fails replay |
| A-12 | `evidence.go:411` | `verify` accepts an unlisted top-level `.git/` and reads every file into memory | reproduced (`.git`) | bundle walker without exemption, with size caps | bundle with `.git/x` is rejected |
| A-15 | `factory.go:462-477`, `redact.go` | redaction covers logs only; diff, post-images, task title and commit subject are not redacted; truncation precedes redaction; encoded forms pass | read | redact literals first and in every text artifact; refuse a bundle whose files contain a passed secret | cases added to the redaction tests |
| A-20 / B-16 | several `_test.go` | tests that pass without testing what they name (unpinned-image test passes without Docker; a nil-journal test cannot fail; a kill test skips though documented as failing) | read | fix each assertion; a switch that turns missing tools into failures in CI | each listed test fails when its property is broken |
| B-05 | `cmd/nonnofactory/main.go:78` | only SIGINT is handled; SIGTERM leaves the child process group running | read | handle SIGTERM and SIGHUP; second signal quits | subprocess test with SIGTERM |
| B-06 | `mcp/mcp.go:199` | the MCP server cannot be cancelled while blocked on input | read | read input in a goroutine | `Serve` returns within a second of cancellation |
| B-07 | `mcp/mcp.go:67,124,146` | the MCP client chooses host paths to write to and read from; results leak absolute paths | read | remove `out_dir`; reject UNC and device paths | absolute `out_dir` is refused |
| B-08 | `evidence.go:171-192` | key creation is racy and non-atomic; existing key mode unchecked | read | exclusive create, atomic rename | concurrent `LoadOrCreateKey` returns one key |
| B-09 | `.github/workflows/ci.yml:100-114` | the CI evidence job builds the judge from the pull request head | read | build the tool from the base revision | workflow reads the base SHA |
| B-10 | `ci.yml:152` | the DCO check skips commits by author name, which anyone can set | read | key on the pull request's account | script test with a spoofed author |
| B-11 | `gitsrc.go:74`, `app.go:303`, `factory.go:419` | untrusted strings (commit subject, adapter name, log tail) reach the terminal, journal and MCP results with control characters | read | escape at print sites; validate in the verifier | one `verdict` line for a hostile adapter name |
| B-12 | `main.go:74` | exit status 1 means both "check failed" and "could not run" | read | distinct codes | extended exit-code test |
| B-13 | `README.md:169`, `docs/plan/*.csv` | status claims not backed by tests: AT-04 "recoverable", NF-036/AT-27 MCP parity, NF-031 done before its dependency, AT-12 worker environment | read | correct the rows or add the tests | each `done` row maps to a named test |
| B-15 | `runlog.go:163-171` | one corrupt record makes `runs` fail entirely; no pruning; wall-clock staleness; 24-bit run id without collision check | reproduced (corrupt record) | skip and report bad records; exclusive create on `Begin` | `List` with a corrupt file returns the rest |
| B-17 | `mcp/mcp.go` | JSON-RPC conformance: batches, wrong error codes, responses treated as requests, unbounded line length | read | bounded reads, correct codes | table test |
| B-18 | `release.yml`, `ci.yml` | tests run in the job that holds release permissions; unpinned Go and `govulncheck`; no race detector or static analysis in CI; `make check` is not "the same as CI" | read | split jobs, pin versions, add `-race` | workflow review |

### Low

| Id | Component | Finding | Confirmed |
| --- | --- | --- | --- |
| A-11 | `factory.go:508`, `runner.go:227` | `regression_proof: true` is emitted with verdict `failed`; container exit 126/127 counts as a failed check, not an infrastructure error | read |
| A-13 | `evidence.go` | verifier accepts statements the spec excludes: empty digests, duplicate change paths, unreferenced `files/*`, logs pointing at any artifact, container isolation without an image | read |
| A-14 | `evidence.go:398`, `policy.go:113` | "strict" parsing accepts trailing data, duplicate keys, case-insensitive keys, lax base64 | reproduced (trailing data) |
| A-16 | `policy.go:105`, `runner.go:172-207` | image pin check is a substring test; mount is read-write; root in the container on Windows | read |
| A-17 | `runner.go:68-88` | on Windows the host `Path` can override a policy `PATH` | suspected |
| A-18 | `policy.go:142` | path validation admits Windows aliases (trailing dot, 8.3 names, device names) | read |
| A-19 | `evidence/diff.go` | `change.diff` is not checked against the post-images | read |
| B-19 | `README.md:99` | documentation overstates how little of the environment the worker receives | read |
| B-20 | `app.go:94-116` | `doctor` prints "temp dir writable" unconditionally | read |
| B-21 | `main.go` | `--task-file` missing from usage; replay-only flags silently ignored | read |
| B-22 | `evidence.go:31`, spec | no revision field or compatibility policy for the evidence format | no evidence |
| B-23 | `CODEOWNERS`, `MAINTAINING.md` | review rules cannot be satisfied with a single owner; private vulnerability reporting depends on a manual setting | read / no evidence |
| B-24 | `app.go` | no machine-readable output | read |
| B-25 | `evidence.go:219` | bundles are world-readable on Unix; partial directories from killed runs are never removed | read |
| B-26 | `examples/live-run` | "do your own run" works only through credentials under the home directory; platform claims have no recorded output | read / no evidence |

### Found sound by the reviewers

DSSE pre-authentication encoding and signature check; tree digest
canonicalisation; Git argument handling (full-id validation, leading `-`
rejected, `--end-of-options`); tar extraction path checks; artifact path
validation in verify, replay and apply; the policy is never read from the
candidate; replay never executes argv taken from a bundle (subject to A-04);
pull request workflows use `pull_request` with read-only permissions and
pass the title through the environment; MCP writes only protocol messages
to standard output and refuses unknown tools and arguments.

## Dimensions with nothing demonstrated

No measurement or test exists at `10759b8` for: performance and scaling
(large repositories, many files, concurrent runs), resource limits (memory,
disk, process count) on checks or workers, cost accounting beyond the
worker's own unverified report, context engineering (the factory passes a
task and nothing else), upgrade and rollback across evidence format
revisions, benchmark results (the benchmark is a design, not a run), and
accessibility beyond the fact that output is plain ASCII without colour.

## Remediation order

Dependencies run top to bottom; items on one line are independent.

1. A-01 + A-06 (tree export) — everything else assumes the tree is right.
2. A-02, A-05 (candidate integrity) · A-04, B-01, A-07 (who chooses what runs).
3. A-03/B-02 (key exposure) · A-11, A-12, A-13, A-14, A-16 (verifier and policy strictness).
4. B-03, B-04, B-15, B-05, B-11, B-07, B-10 (operations and CI).
5. B-13, B-19, A-20/B-16 (claims and tests brought in line).
6. Remaining items: A-08, A-09, A-10, A-15, A-17..A-19, B-06, B-08, B-09,
   B-12, B-17, B-18, B-20..B-26.

## Remediation status

Updated by the remediation change that follows this record. "Fixed" means
the reproduction was repeated against the new build and no longer works, or,
for findings confirmed by reading only, that a test now fails without the fix.

| Finding | Status | Covered by |
| --- | --- | --- |
| A-01, A-06 | fixed; attack repeated, now a scope rejection | `TestAttributesInTheCandidateCannotHideFiles`, `TestExportedContentIsTheStoredBlob`, `TestSubmoduleEntryIsRefused` |
| A-02 | fixed; attack repeated, verdict now `failed` | `TestWorkerCannotPlantFilesInTheCandidate`, `TestCopyRefusesAnExistingDestination` |
| A-03 / B-02 | **partly fixed.** The key no longer reaches any artifact or error text; attack repeated. A worker in process isolation can still read the key and use it elsewhere | `TestSigningKeyNeverReachesAnArtifact`; open as NF-097 |
| A-04 | fixed; attack repeated, replay refused before any command | `TestReplayOfAnUnpinnedRepositoryBundleNeedsTheBase` |
| B-01 | fixed | `TestReplayOfAnUnpinnedFixtureBundleRunsNoForeignCode` (at the replay layer; no test drives it through the MCP transport) |
| A-05 | **partly fixed.** One copy per check; snapshots digested again after the checks; leftover processes killed on Unix when in the process group. A process that detaches, or any leftover on Windows, can still make a run fail, and a race between the last digest and the reading of a file remains possible in process isolation | `TestChecksDoNotShareATree`, `TestCheckThatRewritesTheSnapshotFailsTheRun`; open as NF-098 |
| A-07 | fixed | `TestApplyRefusesABundleMadeUnderAnotherPolicy` |
| A-10 / B-14 | fixed, except that replay isolation still defaults to process | `TestReplayChecksTheRegressionClaim` |
| A-11 | fixed for `regression_proof`; container exit 126/127 unchanged | `TestWorkerCannotPlantFilesInTheCandidate`, `TestVerifierStrictness` |
| A-12 | fixed; attack repeated | `TestVerifierStrictness` |
| A-13 | fixed for digests, repeated changes, stray `files/`, logs pointing at post-images, container without image; extra digest algorithms rejected | `TestVerifierStrictness` |
| A-14 | fixed for trailing data, repeated members and base64; member names are still matched without regard to case | `TestVerifierStrictness`, `TestParseIsStrict` |
| A-15 | **partly fixed.** Secrets are redacted before paths; a bundle whose files contain a passed value is refused. Encoded or split secrets and truncation before redaction are open | `TestPassedSecretInAChangedFileStopsTheBundle`; open as NF-099 |
| A-16 | fixed for image validation; the mount is still read-write and Windows still runs as the container's default user | `TestImageMustBeAPlainPinnedReference` |
| A-20 / B-16 | fixed for the unpinned-image test, the vacuous journal assertion and the kill test; silent skips without Go or Git, and thin CLI tests, are open | the tests themselves; NF-102 |
| B-03 | fixed in the code; build repeated, reports the given version. The release workflow must pass the new variable name, which is a change to a protected workflow file and waits in a separate pull request | `TestBuildTimeVersionIsReported` |
| B-04 | fixed | `TestFinalStatusIsRecordedWhileARecordIsBeingRead` |
| B-05 | fixed in code; no test sends a termination signal | — |
| B-06 | fixed for waiting on input; a tool call in progress still cannot be cancelled by the client | `TestServeStopsWhenCancelled` |
| B-07 | fixed for the output directory and network paths; results still contain absolute paths, and any local directory can be named for reading | `TestClientCannotChooseTheOutputDirectory` |
| B-08 | fixed for creation; the mode of an existing key is still not checked, and there is no rotation command | `TestConcurrentFirstUseYieldsOneKey` |
| B-10 | **open** until the separate pull request with the workflow change is merged; workflow files are protected by this repository's policy and need the owner's decision | — |
| B-11 | fixed at the print sites named and in the verifier | `TestPrintable`, `TestVerifierStrictness` |
| B-13 | corrected in the README and backlog; AT-27 has no parity test | NF-102 |
| B-15 | fixed for corrupt records; retention, clock changes and run id collisions are open | `TestCorruptRecordDoesNotHideTheOthers`; NF-104 |
| B-17 | fixed for batches, wrong version, client responses and line length; tools remain callable before `initialize` | `TestProtocolEdgeCases` |
| B-18 | **open.** The race detector passes when run by hand; adding it to CI waits in the same separate pull request. Job split and version pinning are NF-101 | NF-101 |
| B-19, B-20, B-21 | fixed in documentation, `doctor` and flag handling | `TestReplayOnlyFlagsNeedReplay` |
| A-08, A-09, A-17, A-18, A-19, B-09, B-12, B-22, B-23, B-24, B-25, B-26 | **open** | NF-095, NF-096, NF-100, NF-101, NF-103, NF-104 |

Still unproven after remediation: everything under "Dimensions with nothing
demonstrated", the behaviour on macOS beyond the test suite, and the absence
of further defects of the kinds found here. The fixes were written by the
same author as the defects and have been reviewed by nobody else.
