# Agents

An agent reaches any-sdd as an MCP server, either as a child process (stdio) or over HTTP, and can sit next to any-rag in the same client config. The 24 tools and the any-sdd skill are described in the [MCP quickstart](../quickstart/mcp-stdio.md).

## stdio

The client starts `any-sdd mcp`; `--config` points at the config file (see [`examples/mcp-stdio`](../../examples/mcp-stdio)). With `remote.url` set the process proxies to that server.

```json
{"mcpServers": {
  "any-sdd": {"command": "any-sdd", "args": ["mcp", "--config", "/abs/path/.any-sdd/config.yaml"]},
  "any-rag": {"command": "any-rag", "args": ["mcp", "--config", "/abs/path/.any-rag/config.yaml"]}
}}
```

## HTTP

`any-sdd serve` mounts `/mcp` (role `mcp`); any-rag does the same. Behind OIDC send a bearer token, and `X-Any-Sdd-Tenant` when the token grants several tenants. The JSON shape of an HTTP server entry differs per client; the endpoints are:

| Server | Endpoint |
|---|---|
| any-sdd | `https://sdd.example.com/mcp` |
| any-rag | `https://rag.example.com/mcp` |

## Skill

`any-sdd skills install` writes `.claude/skills/any-sdd/SKILL.md` (`--dir` picks another skills directory, `skills show` prints it). It always overwrites that one file.

```sh ci
any-sdd skills install --dir skills
test -s skills/any-sdd/SKILL.md
```
