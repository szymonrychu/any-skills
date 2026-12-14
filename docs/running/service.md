# Service

`any-skills serve` runs the HTTP API and MCP endpoint selected by `server.roles` (`api`, `mcp`, `ui`, `worker`; the default is `api,mcp,ui`) on `server.listen` (default `127.0.0.1:8080`, override with `--listen`). It migrates the database at start, serves `/healthz` and `/readyz`, and shuts down gracefully on SIGINT or SIGTERM.

- Storage: SQLite (`database.driver: sqlite`) fits one replica; for several use Postgres (`database.driver: postgres`, `database.url` from `ANY_SKILLS_DATABASE__URL`).
- Auth: set `auth.oidc.issuer` (and `audience`, `client_id`). Without it the server accepts only a loopback listen address unless `--insecure`. Tenants and roles come from token groups, see [concepts](../concepts.md).
- Rendered specs reach any-rag with `any-skills rag push` (`rag.url`, `rag.token` or the client credentials trio `rag.token_url`/`rag.client_id`/`rag.client_secret`, `rag.collection`); the `worker` role does it on `rag.interval`.

The commands are in the [service quickstart](../quickstart/service.md), the routes in the [API reference](../reference/api.md), and the container is `ghcr.io/szymonrychu/any-skills:<version>`. For a cluster use the [chart](kubernetes.md).
