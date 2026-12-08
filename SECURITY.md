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
- A worker change outside the allowed paths being accepted.
- Host secrets reaching a worker or a check.
- Path traversal when reading or replaying a bundle.

## Known limitations (not vulnerabilities)

- **No sandbox yet.** Checks run in a temporary copy with a scrubbed
  environment. Code under test can read the host file system and use the
  network. Run only code you trust. Container isolation is planned.
- **A signature proves integrity, not origin,** unless you pin the key with
  `--trusted-key`.
- The local signing key is stored unencrypted in the user's configuration
  directory. It is created with owner-only permissions on Unix; on Windows
  it relies on the access control of the user profile.
- Check logs are stored as captured and may contain local paths. Redaction
  is planned.
- On timeout the check process is killed, but processes it started may
  outlive it.
