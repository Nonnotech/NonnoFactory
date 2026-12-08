# MCP server

`nonnofactory mcp` exposes NonnoFactory to any client that speaks the
[Model Context Protocol](https://modelcontextprotocol.io), over the stdio
transport (one JSON-RPC 2.0 message per line). Supported protocol revisions:
`2025-06-18`, `2025-03-26`, `2024-11-05`.

## Configure a client

Most clients accept a block like this:

```json
{
  "mcpServers": {
    "nonnofactory": { "command": "nonnofactory", "args": ["mcp"] }
  }
}
```

For example, with Claude Code: `claude mcp add nonnofactory -- nonnofactory mcp`.

## Tools

| Tool | Arguments | Result |
| --- | --- | --- |
| `doctor` | none | Environment report; error if the demo cannot run |
| `demo_run` | `isolation` (optional) | Runs the fixture flow, returns the log, bundle path and key id. The bundle is written under the server's state directory |
| `evidence_verify` | `bundle_dir`, `trusted_key`, `require_isolation`, `replay` (all but the first optional) | Verification report; error with the rejection reason |

Tool results are text. `isError` is true when a check failed or a bundle was
rejected.

## What is deliberately missing

There is no `attest`, `run` or `apply` tool. `evidence_verify` replays only
a fixture bundle whose candidate is the fixture's own recorded fix: any other
candidate is code that came with the bundle, and a `trusted_key` named by the
client that supplied the bundle proves nothing to the server. Attesting or replaying a repository runs the commands of a policy, and
over MCP the client would pick the repository, the base commit and therefore
the policy. An agent could then choose the commands that judge its own work.
Run `nonnofactory attest` from the CLI or from CI, where a person or a
pipeline you control chooses the base.

An agent can still do the useful half: verify evidence that someone else
produced, and report the result.

## Security properties

- The server calls the same functions as the CLI.
- No tool accepts a command, an argv, a policy or a repository. Unknown
  arguments and unknown tools are refused.
- `demo_run` output is fixture evidence and says so. An agent must not
  present it as evidence about a real repository.
- The server only writes protocol messages to stdout.
- A client does not choose where the server writes: there is no output
  directory argument. `bundle_dir` is read, never written, and network
  paths are refused. A client can still make the server read any local
  directory the server's user can read; run the server as a user for whom
  that is acceptable.
- One request per line, at most 4 MiB. Batches are refused. A longer line is
  answered with an error and not buffered.
- Tool results contain absolute paths of the machine the server runs on.

## Try it by hand

```sh
printf '%s\n' \
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"sh","version":"0"}}}' \
  '{"jsonrpc":"2.0","method":"notifications/initialized"}' \
  '{"jsonrpc":"2.0","id":2,"method":"tools/list"}' | nonnofactory mcp
```
