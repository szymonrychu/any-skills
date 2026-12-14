# Running any-skills

One binary, several ways to run it. Pick a mode; each page has the commands.

| Mode | Page | First walk-through |
|------|------|--------------------|
| Local CLI | [local-cli.md](local-cli.md) | [quickstart](../quickstart/local-cli.md) |
| MCP over stdio | [mcp-stdio.md](mcp-stdio.md) | [quickstart](../quickstart/mcp-stdio.md) |
| MCP over HTTP | [mcp-http.md](mcp-http.md) | [service quickstart](../quickstart/service.md) |
| Service (container) | [service.md](service.md) | [quickstart](../quickstart/service.md) |
| Remote client | [remote-client.md](remote-client.md) | [quickstart](../quickstart/remote-client.md) |
| Kubernetes via the chart | [kubernetes.md](kubernetes.md) | |
| Web UI | [web-ui.md](web-ui.md) | |

Guides: [agents](../guides/agents.md), [OIDC and tenants](../guides/oidc-and-tenants.md), [any-rag push](../guides/rag.md), [operations](../guides/operations.md).

Get the binary first: [install](install.md). The keys are in the [configuration reference](../reference/config.md).

CI runs every `sh ci` block of the quickstarts and these pages (`mise run docs:quickstart`); the chart is linted and rendered by `mise run check:chart`.
