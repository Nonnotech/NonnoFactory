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
- A candidate commit influencing the policy that judges it.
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
- Host paths are redacted from check logs, but secrets printed by a check
  are not. Do not share bundles from checks that print credentials.
- A policy is trusted as written. `attest` runs its commands on your
  machine; only attest against a base commit whose policy you trust.
