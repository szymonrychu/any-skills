# MCP over HTTP

`any-skills serve` mounts the same 24 tools at `/mcp` (streamable HTTP, stateless) when `server.roles` includes `mcp` (default `api,mcp,ui`). Without `auth.oidc.issuer` every caller is the local principal and the listen address must be loopback; with it send a bearer token, and unauthenticated requests get a 401 that points at the issuer (RFC 9728 metadata at `/.well-known/oauth-protected-resource`, using `server.public_url`).

```sh ci
export ANY_SKILLS_DATABASE__URL="file:$PWD/running-http.db"
(exec any-skills serve --listen 127.0.0.1:7880 2>/dev/null) &
server=$!
curl -sf --retry 30 --retry-delay 1 --retry-connrefused http://127.0.0.1:7880/readyz
curl -sf http://127.0.0.1:7880/mcp -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}' | grep -q '"name":"spec_create"'
kill "$server"
```

Point an MCP client at `http://127.0.0.1:7880/mcp`. See [service](service.md) for running it for real.
