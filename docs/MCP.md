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
| `demo_run` | `out_dir` (optional) | Runs the fixture flow, returns the log, bundle path and key id |
| `evidence_verify` | `bundle_dir`, `trusted_key` (optional), `replay` (optional) | Verification report; error with the rejection reason |

Tool results are text. `isError` is true when a check failed or a bundle was
rejected.

## Security properties

- The server calls the same functions as the CLI and has no other authority.
- No tool accepts a command, an argv or a policy. Unknown arguments and
  unknown tools are refused.
- `demo_run` output is fixture evidence and says so. An agent must not
  present it as evidence about a real repository.
- The server only writes protocol messages to stdout.

## Try it by hand

```sh
printf '%s\n' \
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"sh","version":"0"}}}' \
  '{"jsonrpc":"2.0","method":"notifications/initialized"}' \
  '{"jsonrpc":"2.0","id":2,"method":"tools/list"}' | nonnofactory mcp
```
