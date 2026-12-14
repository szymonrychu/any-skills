# Agents

An agent reaches any-skills as an MCP server, either as a child process (stdio) or over HTTP, and can sit next to any-rag in the same client config. The 24 tools and the any-skills skill are described in the [MCP quickstart](../quickstart/mcp-stdio.md).

## stdio

The client starts `any-skills mcp`; `--config` points at the config file (see [`examples/mcp-stdio`](../../examples/mcp-stdio)). With `remote.url` set the process proxies to that server.

```json
{"mcpServers": {
  "any-skills": {"command": "any-skills", "args": ["mcp", "--config", "/abs/path/.any-skills/config.yaml"]},
  "any-rag": {"command": "any-rag", "args": ["mcp", "--config", "/abs/path/.any-rag/config.yaml"]}
}}
```

## HTTP

`any-skills serve` mounts `/mcp` (role `mcp`); any-rag does the same. Behind OIDC send a bearer token, and `X-Any-Skills-Tenant` when the token grants several tenants. The JSON shape of an HTTP server entry differs per client; the endpoints are:

| Server | Endpoint |
|---|---|
| any-skills | `https://skills.example.com/mcp` |
| any-rag | `https://rag.example.com/mcp` |

## Skill

`any-skills skills install` writes `.claude/skills/any-skills/SKILL.md` (`--dir` picks another skills directory, `skills show` prints it). It always overwrites that one file.

```sh ci
any-skills skills install --dir skills
test -s skills/any-skills/SKILL.md
```
