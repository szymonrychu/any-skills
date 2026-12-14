# Agents

An agent reaches any-skills as an MCP server, either as a child process (stdio) or over HTTP. The server starts with no tools; the quickstart shows the handshake: [MCP quickstart](../quickstart/mcp-stdio.md).

## stdio

The client starts `any-skills mcp`; `--config` points at the config file (see [`examples/mcp-stdio`](../../examples/mcp-stdio)). With `remote.url` set the process proxies to that server.

```json
{"mcpServers": {
  "any-skills": {"command": "any-skills", "args": ["mcp", "--config", "/abs/path/.any-skills/config.yaml"]}
}}
```

## HTTP

`any-skills serve` mounts `/mcp` (role `mcp`). Behind OIDC send a bearer token, and `X-Any-Skills-Tenant` when the token grants several tenants. The JSON shape of an HTTP server entry differs per client; the endpoint is `https://skills.example.com/mcp`.

The server needs only a valid config to start; check it before registering it in a client:

```sh ci
any-skills config validate
```
