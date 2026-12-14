# any-skills

Skills for AI agents, served from one Go binary: CLI, MCP server (stdio and streamable HTTP), HTTP API and web UI over SQLite or Postgres, with OIDC sign-in and tenants from groups.

This is the service skeleton: principals, roles, tenants, the admin backup, `whoami`, an MCP server with no tools yet and a web home page. The skills domain arrives on top of it.

## Install

`go install github.com/szymonrychu/any-skills/cmd/any-skills@latest`, a release zip, or the container image `ghcr.io/szymonrychu/any-skills`. See [install](docs/running/install.md).

## Try it

```sh
any-skills whoami
any-skills serve        # API, MCP and web UI on 127.0.0.1:8080
```

## Documentation

- [Concepts](docs/concepts.md)
- [Quickstarts](docs/quickstart/local-cli.md): local CLI, MCP over stdio, service and container, remote client
- [Running it](docs/running/README.md) and the [guides](docs/guides/operations.md)
- References: [CLI](docs/reference/cli/any-skills.md), [configuration](docs/reference/config.md), [HTTP API](docs/reference/api.md)

## Development

`mise install`, then `mise run lint` and `mise run test`. See [AGENTS.md](AGENTS.md).

Licensed under the Apache License 2.0; see [LICENSE](LICENSE).
