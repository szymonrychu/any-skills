# Quickstart: MCP over stdio

`any-skills mcp` serves 24 tools (`spec_create`, `spec_list`, `spec_get`, `spec_update`, `doc_put`, `doc_get`, `approve`, `task_create`, `task_get`, `task_update`, `task_list`, `edge_add`, `edge_remove`, `graph`, `history`, `card_add`, `card_update`, `card_move`, `card_delete`, `card_split`, `card_join`, `card_tree_add`, `outline_get`, `outline_publish`) on stdin and stdout for a local MCP client. Stdout carries only protocol frames; logs go to stderr. `doc_put` takes any kind (custom ones too) and splits the body at its headings into that kind's card tree. The tool descriptions and the server instructions carry the any-skills skill, so an agent needs nothing else.

Speak the protocol by hand: initialize, list the tools, create a spec. The server answers every request it read before stdin closes, then exits.

```sh ci
export ANY_SKILLS_DATABASE__URL="file:$PWD/mcp-stdio.db"
printf '%s\n' \
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"quickstart","version":"0"}}}' \
  '{"jsonrpc":"2.0","method":"notifications/initialized"}' \
  '{"jsonrpc":"2.0","id":2,"method":"tools/list"}' \
  '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"spec_create","arguments":{"name":"from-mcp","title":"Created over MCP"}}}' |
  any-skills mcp 2>/dev/null >mcp.out
grep -q '"name":"graph"' mcp.out
grep -q 'from-mcp' mcp.out
any-skills spec list
```

Register it in an MCP client as a command with the database URL in its environment:

```json
{"mcpServers": {"any-skills": {"command": "any-skills", "args": ["mcp"],
  "env": {"ANY_SKILLS_DATABASE__URL": "file:/home/me/skills.db"}}}}
```

Install the skill for Claude Code with `any-skills skills install` (writes `.claude/skills/any-skills/SKILL.md`; `skills show` prints it). With `remote.url` set the same command proxies every tool call to the remote, see [remote client](remote-client.md).
