# MCP over stdio

An MCP client starts `any-skills mcp` as a child process and talks over stdin and stdout (logs go to stderr). It uses the local database of its config as the local principal, or proxies to `remote.url` when set. Registration and a hand-driven session are in the [quickstart](../quickstart/mcp-stdio.md).

```sh ci
export ANY_SKILLS_DATABASE__URL="file:$PWD/running-stdio.db"
printf '%s\n' \
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"run-page","version":"0"}}}' \
  '{"jsonrpc":"2.0","method":"notifications/initialized"}' \
  '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"spec_list","arguments":{}}}' |
  any-skills mcp 2>/dev/null | grep -q '"id":2'
any-skills skills show >/dev/null
```

`any-skills skills install [--dir .claude/skills]` writes the skill the server also sends as its instructions.
