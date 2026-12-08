# Evidence bundle format, version 0

Schema identifier: `nonnofactory.evidence/v0`

**Stability:** v0 is experimental and may change incompatibly until v1 is
frozen at gate F1. A verifier MUST reject a schema identifier it does not
know.

The key words MUST, MUST NOT, SHOULD and MAY are used as in RFC 2119.

## 1. Layout

A bundle is a directory:

```
manifest.json          the statement
manifest.sig           signature over the exact bytes of manifest.json
change.diff            human-readable unified diff (informative)
files/<path>           post-image of every added or modified file
checks/<phase>-<id>.log  captured output of each check
```

Every file other than `manifest.json` and `manifest.sig` MUST be listed in
`artifacts`. A verifier MUST reject a bundle that contains an unlisted file,
a missing file, a digest or size mismatch, or an artifact path that is
absolute, contains `..`, or uses a backslash.

## 2. Digests

All digests are written as `sha256:<64 lowercase hex>`.

**Tree digest.** For a directory tree, take every regular file except
anything under a top-level `.git` directory. Use the path relative to the
root with `/` separators. Sort paths bytewise. The tree digest is the SHA-256
of the concatenation, for each file in order, of:

```
<path> 0x00 <lowercase hex sha256 of the file content> 0x0A
```

File modes are not part of the v0 digest (portability across Windows).
Symbolic links MUST cause an error.

**Policy digest.** SHA-256 of the JSON encoding of the `policy` object with
its `digest` member set to the empty string, encoded with members in the
order given in section 3 and no insignificant whitespace.

## 3. manifest.json

```jsonc
{
  "schema": "nonnofactory.evidence/v0",
  "run_id": "20261208T101500Z-9f2c1a",
  "created_at": "2026-12-08T10:15:00Z",
  "tool": { "name": "nonnofactory", "version": "0.0.1-dev" },
  "evidence_class": "fixture",          // "fixture" | "live"
  "task": { "id": "…", "title": "…" },
  "source": {
    "kind": "fixture",                  // "fixture" | "git"
    "id": "slugify",
    "base_tree": "sha256:…",
    "git_commit": ""                    // set when kind is "git"
  },
  "adapter": { "name": "fixture", "kind": "deterministic-fixture", "model": "" },
  "policy": {
    "digest": "sha256:…",
    "allowed_paths": ["slug.go"],
    "protected_paths": ["slug_test.go", "go.mod"],
    "checks": [ { "id": "unit", "argv": ["go","test","-count=1","./..."], "timeout_seconds": 120 } ]
  },
  "candidate": {
    "tree": "sha256:…",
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
  "environment": { "os": "linux", "arch": "amd64", "runtime": "go1.24.2", "isolation": "tempdir-copy" },
  "verdict": "verified",                // "verified" | "failed"
  "artifacts": [ { "path": "change.diff", "sha256": "sha256:…", "size": 412 } ]
}
```

`status` is one of `added`, `modified`, `deleted`. A deleted file has an
empty `sha256` and no post-image.

## 4. manifest.sig

```json
{ "alg": "ed25519", "key_id": "sha256:…", "public_key": "<base64>", "signature": "<base64>" }
```

`signature` is Ed25519 over the exact bytes of `manifest.json`. `key_id` is
the SHA-256 of the raw 32-byte public key.

The public key travels with the bundle, so a valid signature alone proves
**integrity, not origin**. Origin is established only when the verifier pins
the expected key out of band (`nonnofactory verify --trusted-key <key_id>`).
A verifier MUST report whether the signer was pinned.

## 5. Verification rules

A verifier MUST check, and fail on the first violation of:

1. Known `schema`.
2. Signature valid for `manifest.json`; `key_id` matches `public_key`; if a
   trusted key is required, `key_id` equals it.
3. Artifact set, sizes and digests (section 1).
4. `policy.digest` recomputes.
5. Every change path is matched by `allowed_paths` and by no
   `protected_paths` entry.
6. Every post-image digest equals the `sha256` of its change entry.
7. For `verdict: "verified"`: for **every** check id in `policy.checks` there
   is a `candidate` phase result whose `tree` equals `candidate.tree`, whose
   `argv` equals the policy argv, with `exit_code` 0 and `timed_out` false.
   A missing check is a failure, not a skip.
8. `regression_proof` is true only if at least one `base` phase check on
   `source.base_tree` ended with a non-zero exit code and did not time out.
9. Each pair of `phase` and `id` appears at most once in `checks`, `phase`
   is `base` or `candidate`, and every check log is a listed artifact.
10. `evidence_class` is `fixture` whenever `adapter.kind` is
   `deterministic-fixture`.

Path patterns are exact relative paths, or a directory prefix ending in `/`.

## 6. Replay

Integrity verification does not re-run anything. Replay rebuilds the
candidate from a trusted copy of the base plus `files/`, confirms the tree
digest equals `candidate.tree`, and re-runs the checks.

A replaying verifier MUST take the commands from its own trusted policy and
MUST require that policy's digest to equal `policy.digest`. It MUST NOT
execute `argv` read from the bundle.

## 7. What a bundle does not prove

- That the checks are sufficient for the task.
- That the environment was isolated (see `environment.isolation`).
- Who produced it, unless the key was pinned.
- Anything about a tree other than `candidate.tree`.
