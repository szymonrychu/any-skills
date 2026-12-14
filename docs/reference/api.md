# HTTP API

Served by `any-skills serve` under `/api/v1`, JSON in and out. Without `auth.oidc.issuer` every client is the local principal; with it send `Authorization: Bearer <token>` and, when the token grants several tenants, `X-Any-Skills-Tenant`.

| Route | Purpose | Success |
|---|---|---|
| `GET /healthz`, `GET /readyz` | liveness, store readiness | 200 |
| `GET /api/v1/whoami` | subject, tenant, groups, admin and the roles held | 200 |
| `/mcp` | MCP streamable HTTP, same principal | |

Errors are `{"error": "<message>"}` with 400 invalid input, 401 unauthenticated, 403 forbidden, 404 not found, 409 conflict or already exists, 413 body too large.
