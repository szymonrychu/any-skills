# Quickstart: remote client

With `remote.url` set, every data command (`spec`, `doc`, `approve`, `approvals`, `task`, `edge`, `graph`, `history`, `whoami`) and `any-skills mcp` call that instance over its API instead of a local database. The remote decides tenant and roles from your token; nothing in the client config can widen access. Plain `http://` is accepted only for loopback hosts, because it would send the token in clear.

Config for a shared instance (`.any-skills/config.yaml`; replace the example.com hosts):

```yaml
remote:
  url: https://skills.example.com
auth:
  oidc:
    issuer: https://id.example.com/realms/main
    client_id: any-skills-cli
```

```sh
any-skills login --device   # or without --device for a loopback browser redirect
any-skills whoami
any-skills spec list
```

`login` caches the token per `remote.url` in the user config directory (mode 0600) and refreshes it; `any-skills logout` forgets it. In CI skip `login` and export `ANY_SKILLS_REMOTE__TOKEN`. The same commands against a server on loopback without auth, with `remote.url` set from the environment:

```sh ci
(exec env ANY_SKILLS_DATABASE__URL="file:$PWD/remote-server.db" any-skills serve --listen 127.0.0.1:7879 2>/dev/null) &
server=$!
curl -sf --retry 30 --retry-delay 1 --retry-connrefused http://127.0.0.1:7879/readyz
export ANY_SKILLS_REMOTE__URL=http://127.0.0.1:7879
any-skills whoami
any-skills spec create remote-demo --title "Created through the client"
any-skills spec list | grep -q remote-demo
kill "$server"
```

`serve` ignores `remote.url` and always uses its own database; `rag push` always works on the local database and is refused when `remote.url` is set.
