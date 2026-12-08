# Security policy

## Reporting a vulnerability

Please do not open a public issue. Use GitHub's private reporting:
**Security → Report a vulnerability** on this repository.

Include what you did, what happened, what you expected, and the version or
commit. You will get an acknowledgement within three working days and a
status update at least every seven days until it is resolved. We credit
reporters unless asked not to.

## Supported versions

Before 1.0, only the latest release and `main` receive fixes.

## What counts

NonnoFactory's job is to make evidence trustworthy, so these are in scope and
treated as high severity:

- A bundle that verifies although an artifact, the manifest, the policy or
  the change scope was altered.
- A `verified` verdict without every expected check passing on the exact
  candidate tree.
- Repository content, task text, model output, a bundle or an MCP client
  causing a command to run that trusted policy did not name.
- A candidate commit or a worker command influencing the policy or the
  checks that judge it.
- A credential in a recognised format, or the value of a passed variable,
  surviving in a stored log.
- `apply` creating a commit whose content differs from the judged candidate,
  or touching the working tree.
- A check in container isolation reaching the network, the host environment
  or files outside its mount.
- A worker change outside the allowed paths being accepted.
- Host secrets reaching a worker or a check.
- Path traversal when reading or replaying a bundle.

## Known limitations (not vulnerabilities)

- **Process isolation, the default, is not a sandbox.** Checks run in a
  temporary copy with a scrubbed environment, but code under test can read
  the host file system and use the network. Use `--isolation container` for
  code you do not trust, and `--require-isolation container` when verifying.
- **Container isolation relies on Docker** and on the image named in the
  policy. It is as strong as that container runtime; it is not a virtual
  machine.
- **A signature proves integrity, not origin,** unless you pin the key with
  `--trusted-key`.
- The local signing key is stored unencrypted in the user's configuration
  directory. It is created with owner-only permissions on Unix; on Windows
  it relies on the access control of the user profile.
- **Anything that runs as you can read that key.** The command given to
  `run`, and code under test in process isolation, run as your user. They
  can read the signing key and then sign whatever they like. NonnoFactory
  keeps the key out of every log and refuses to write a bundle whose files
  contain it, but it cannot stop it being read or sent elsewhere. Evidence
  signed on a machine that ran untrusted code in process isolation is only
  as trustworthy as that code. For evidence others rely on, run the checks
  with `--isolation container` and do not run untrusted agents under the
  account that holds the key. Confining the agent itself is not implemented.
- The command given to `run` executes on your machine as you, with a reduced
  environment. NonnoFactory protects neither the machine nor, in process
  isolation, the signing key from it. Run agents you would run anyway.
- Processes that a worker or a check leaves behind are killed when it exits
  on Unix if they stayed in its process group; a process that detached
  itself, and any leftover process on Windows, is not. The factory therefore
  digests every tree again before it relies on it, and fails the run if a
  tree changed, but a leftover process can still make runs fail.
- Replay executes code from your repository's policy and, for the built-in
  fixture, the candidate. It refuses to do so for a bundle whose signer you
  did not pin unless you name the base commit yourself.
- Credential redaction is pattern based. It removes known token formats and
  the values of passed variables, not secrets it cannot recognise.
- A policy is trusted as written. `attest` runs its commands on your
  machine; only attest against a base commit whose policy you trust.
