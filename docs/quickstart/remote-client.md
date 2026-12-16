# Quickstart: remote client

With `remote.url` set, every data command (`whoami`, `skill`, `category`) and `any-skills mcp` call that instance over its API instead of a local database. The remote decides tenant and roles from your token; nothing in the client config can widen access. Plain `http://` is accepted only for loopback hosts, because it would send the token in clear.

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
```

`login` caches the token per `remote.url` in the user config directory (mode 0600) and refreshes it on use, before each request; `any-skills logout` revokes it at the identity provider and forgets it. In CI skip `login` and export `ANY_SKILLS_REMOTE__TOKEN`. The same commands against a server on loopback without auth, with `remote.url` set from the environment:

```sh ci
(exec env ANY_SKILLS_DATABASE__URL="file:$PWD/remote-server.db" any-skills serve --listen 127.0.0.1:7879 2>/dev/null) &
server=$!
curl -sf --retry 30 --retry-delay 1 --retry-connrefused http://127.0.0.1:7879/readyz
export ANY_SKILLS_REMOTE__URL=http://127.0.0.1:7879
any-skills whoami | grep -q 'roles=\[reader writer admin\]'
any-skills category create ops
any-skills skill list | wc -l | grep -q '^ *0$'
kill "$server"
```

`serve` ignores `remote.url` and always uses its own database.
