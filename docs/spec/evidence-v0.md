# Evidence bundle format, version 0

Predicate type:
`https://github.com/Nonnotech/NonnoFactory/blob/main/docs/spec/evidence-v0.md`

**Stability:** v0 is experimental and may change incompatibly until it is
frozen as v1. A verifier MUST reject a predicate type it does not know.

The key words MUST, MUST NOT, SHOULD and MAY are used as in RFC 2119.

## 1. Built on existing standards

A bundle is an [in-toto Statement v1](https://github.com/in-toto/attestation/blob/main/spec/v1/statement.md)
carried in a [DSSE envelope](https://github.com/secure-systems-lab/dsse/blob/master/envelope.md),
stored next to the files it describes. Any DSSE implementation can check the
signature and any in-toto consumer can read the subjects without knowing
anything about NonnoFactory. Only the predicate (section 4) is specific to
this project.

## 2. Layout

```
attestation.dsse.json    DSSE envelope; the payload is the in-toto Statement
public-key.json          the signer's public key (a hint, see section 5)
change.diff              human-readable unified diff (informative)
files/<path>             post-image of every added or modified file
checks/<phase>-<id>.log  captured output of each check
worker.log               output of the worker command, when there was one
```

Every file other than `attestation.dsse.json` and `public-key.json` MUST be
listed in `predicate.artifacts`. A verifier MUST reject a bundle that
contains an unlisted file, a missing file, a digest mismatch, a symbolic
link, or an artifact name that is absolute, contains `..`, a backslash or a
colon. No directory of a bundle is exempt from this, whatever its name. A
file under `files/` MUST be the post-image of a change. A verifier MAY refuse
a bundle that holds a file larger than a limit it states; the reference
verifier's limit is 256 MiB per file.

All JSON in a bundle is read strictly: unknown members, a member named twice
in one object, and anything after the single JSON value are errors. Base64
is the standard alphabet with canonical padding and no line breaks.

## 3. Envelope, statement and digests

The envelope has `payloadType` `application/vnd.in-toto+json`, the statement
as base64 `payload`, and one or more `signatures` of `{keyid, sig}`. A
signature is Ed25519 over the DSSE pre-authentication encoding:

```
"DSSEv1" SP len(payloadType) SP payloadType SP len(payload) SP payload
```

The statement:

```jsonc
{
  "_type": "https://in-toto.io/Statement/v1",
  "subject": [
    { "name": "candidate",
      "digest": { "nonnofactoryTreeV0": "<hex>", "gitCommit": "<commit id>" } },
    { "name": "slug.go", "digest": { "sha256": "<hex>" } }
  ],
  "predicateType": "https://github.com/Nonnotech/NonnoFactory/blob/main/docs/spec/evidence-v0.md",
  "predicate": { … }
}
```

**Subjects.** The first subject is the candidate, identified by its tree
digest and, for a Git source, also by its commit id. Then one subject per
added or modified file, in the order of `predicate.candidate.changes`, each
with the plain SHA-256 of the file. The subject list MUST be exactly what
the predicate implies; a verifier MUST reject any other list.

**Tree digest (`nonnofactoryTreeV0`).** Take every regular file of a
directory tree except anything under a top-level `.git` directory. Use the
path relative to the root with `/` separators. Sort paths bytewise. The
digest is the SHA-256 of the concatenation, for each file in order, of:

```
<path> 0x00 <lowercase hex sha256 of the file content> 0x0A
```

File modes are not part of the digest. Symbolic links MUST cause an error.

For a Git source, the tree of a commit is the set of blobs the commit's
tree object names, byte for byte as stored: no line-ending conversion, no
filter, and no attribute found in the repository applies. One commit gives
one tree on every platform, and a commit cannot use `.gitattributes`
(`export-ignore`, `export-subst`, `ident`, `eol`, filters) to hide a file
or alter its content. An implementation MUST NOT obtain the tree with
`git archive`. A tree entry that is not a regular file (a symbolic link or
a submodule) MUST cause an error.

Inside the predicate, digests are written `sha256:<64 lowercase hex>`.
In-toto digest sets (subjects and artifacts) hold bare hex, as in-toto
requires.

**Policy digest.** SHA-256 of the JSON encoding of the `policy` object with
`digest` set to the empty string: members in the order listed in section 4,
no insignificant whitespace, no HTML escaping, optional members omitted when
empty or false, and `env` keys sorted bytewise.

## 4. Predicate

```jsonc
{
  "run_id": "20261208T101500Z-9f2c1a",
  "created_at": "2026-12-08T10:15:00Z",
  "tool": { "name": "nonnofactory", "version": "0.1.0" },
  "evidence_class": "live",              // "fixture" | "live"
  "task": { "id": "…", "title": "…" },
  "source": {
    "kind": "git",                       // "fixture" | "git"
    "id": "",                            // fixture name, for a fixture
    "base_tree": "sha256:…",
    "git_commit": "<base commit id>"     // git only
  },
  "adapter": { "name": "git-commit", "kind": "external", "model": "" },
  "worker": { "duration_ms": 22493, "log": "worker.log" },   // only when a worker process ran
  "policy": {
    "digest": "sha256:…",
    "allowed_paths": ["**"],
    "protected_paths": ["tests/", "nonnofactory.json"],
    "checks": [ { "id": "unit", "argv": ["go","test","./..."], "timeout_seconds": 600 } ],
    "env": { "NAME": "value" },          // optional
    "image": "name@sha256:…",            // optional, for container isolation
    "network": false                     // optional
  },
  "candidate": {
    "tree": "sha256:…",
    "git_commit": "<candidate commit id>",   // when the candidate is a commit
    "changes": [ { "path": "slug.go", "status": "modified", "sha256": "sha256:…" } ]
  },
  "checks": [
    { "id": "unit", "phase": "base", "tree": "sha256:…", "argv": ["…"],
      "exit_code": 1, "timed_out": false, "duration_ms": 900,
      "log": "checks/base-unit.log", "log_truncated": false },
    { "id": "unit", "phase": "candidate", "tree": "sha256:…", "argv": ["…"],
      "exit_code": 0, "timed_out": false, "duration_ms": 850,
      "log": "checks/candidate-unit.log", "log_truncated": false }
  ],
  "regression_proof": true,
  "environment": { "os": "linux", "arch": "amd64", "runtime": "go1.24", "isolation": "container" },
  "verdict": "verified",                 // "verified" | "failed"
  "artifacts": [ { "name": "change.diff", "digest": { "sha256": "<hex>" } } ]
}
```

`status` is `added`, `modified` or `deleted`. A deleted file has an empty
`sha256` and no post-image. `isolation` is `process` or `container`.

Path patterns in a policy are an exact relative path, a directory prefix
ending in `/`, or `**` for every path. Protected patterns win over allowed
ones and are compared case-insensitively.

`worker.duration_ms` is measured by the producer of the bundle.
`worker.log` is the worker's own output and is not trusted: a statement in
it, such as "the tests pass" or a cost figure, is a claim, not evidence.

`regression_proof` true means a check failed on the base and the checks pass
on the candidate: the change fixed something observable. It is never true
with a `failed` verdict. False with a `verified` verdict means the checks
passed on both: no regression was introduced, and nothing more is claimed.

`task.title`, `task.id`, `adapter.name`, `adapter.kind`, `run_id` and
`tool.version` are single lines without control characters. `candidate.changes`
is sorted bytewise by path and names each path once.

## 5. Signer

`public-key.json` is `{ "alg": "ed25519", "key_id": "sha256:…", "public_key": "<base64>" }`.
`key_id` is the SHA-256 of the raw 32-byte public key and equals the
envelope's `keyid`.

The key travels with the bundle, so a valid signature alone proves
**integrity, not origin**. Origin is established only when the verifier pins
the expected key id out of band (`nonnofactory verify --trusted-key`). A
verifier MUST report whether the signer was pinned.

## 6. Verification rules

A verifier MUST check, and fail on the first violation of:

1. The envelope parses strictly and has the in-toto payload type.
2. `key_id` matches `public_key`; a pinned key id, if given, equals it; at
   least one envelope signature by that key verifies over the payload.
3. Known statement type and predicate type; no unknown members anywhere.
4. The subject list is exactly the one implied by the predicate.
5. Artifact set and digests (section 2). Each artifact carries exactly one
   digest, `sha256`.
6. The policy is well formed and `policy.digest` recomputes.
7. `source.kind` is known. A Git source names the full base commit id, and
   the candidate commit id when the candidate is a commit; a fixture source
   names none.
8. Every change path is matched by `allowed_paths` and by no
   `protected_paths` entry, and every post-image digest equals the `sha256`
   of its change. The change list is sorted by path without repetition, and
   every artifact under `files/` is the post-image of a listed change.
9. Each pair of `phase` and `id` appears at most once in `checks`, `phase`
   is `base` or `candidate`, and every check log, and the worker log when
   `worker` is present, is a listed artifact that is not a post-image.
10. For `verdict: "verified"`: for **every** check in `policy.checks` there
    is a `candidate` result whose `tree` equals `candidate.tree`, whose
    `argv` equals the policy argv, with `exit_code` 0 and `timed_out` false.
    A missing check is a failure, not a skip.
11. `regression_proof` is true only if the verdict is `verified` and a
    `base` check on `source.base_tree` ended with a non-zero exit code and
    did not time out.
12. `evidence_class` is `fixture` whenever `adapter.kind` is
    `deterministic-fixture`.
13. If the verifier requires an isolation level, `environment.isolation`
    equals it. `container` isolation is claimed only with a `policy.image`.
14. Every tree digest and file digest in the predicate has the form
    `sha256:<64 lowercase hex>`, and the descriptive members named in
    section 4 contain no control characters or line breaks.

## 7. Replay

Integrity verification does not re-run anything. Replay obtains the base and
the candidate from a source the verifier trusts — the built-in fixture, or
the verifier's own clone at the named commits — confirms both tree digests
and the change list, and re-runs the checks. When the candidate is not a
commit, it is rebuilt from the trusted base plus `files/`, and the tree
digest decides whether the post-images are the ones that were judged.

A replaying verifier MUST resolve the policy itself, from the same trusted
source, and MUST require its digest to equal `policy.digest`. It MUST NOT
execute `argv` read from the bundle.

Replay runs the checks of both phases and MUST fail unless every recorded
result comes out the same way (passed or not), the verdict agrees, and a
claimed `regression_proof` is borne out by a failing base check.

Replay executes code, and a bundle whose signer is not pinned is only
consistent with itself. A replaying verifier MUST therefore not let such a
bundle decide what runs:

- For a Git source, the commands come from the policy at the base commit.
  Unless the signer is pinned, the operator MUST name the base commit, and
  it MUST equal `source.git_commit`.
- For a fixture source, the candidate is rebuilt from `files/` and then
  compiled or executed by the checks. Unless the signer is pinned, the
  candidate tree MUST equal the fixture's own recorded fix.

A key named by the party that supplied the bundle does not pin the signer.

## 8. What a bundle does not prove

- That the checks are sufficient for the task.
- Who produced it, unless the key was pinned.
- Anything about a tree other than the candidate tree.
- With `process` isolation: that the checks could not reach the network or
  other files on the machine that ran them.
- That the policy was a good one. It proves which policy was applied and
  that the candidate did not change it.
