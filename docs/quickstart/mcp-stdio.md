# Quickstart: MCP over stdio

`any-skills mcp` serves MCP on stdin and stdout for a local MCP client. It serves the getting tools and, for a writer, the editing tools. Stdout carries only protocol frames; logs go to stderr.

Speak the protocol by hand: initialize, list the tools, then list the skills (the local user is admin, so all 29 tools are there). The server answers every request it read before stdin closes, then exits.

```sh ci
export ANY_SKILLS_DATABASE__URL="file:$PWD/mcp-stdio.db"
printf '%s\n' \
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"quickstart","version":"0"}}}' \
  '{"jsonrpc":"2.0","method":"notifications/initialized"}' \
  '{"jsonrpc":"2.0","id":2,"method":"tools/list"}' |
  any-skills mcp 2>/dev/null >mcp.out
grep -q '"id":1' mcp.out
grep -q '"id":2' mcp.out
grep -q '"skill_get"' mcp.out
grep -q '"card_update"' mcp.out
```

Register it in an MCP client as a command with the database URL in its environment:

```json
{"mcpServers": {"any-skills": {"command": "any-skills", "args": ["mcp"],
  "env": {"ANY_SKILLS_DATABASE__URL": "file:/home/me/skills.db"}}}}
```

With `remote.url` set the same command proxies every tool call to the remote, see [remote client](remote-client.md).
