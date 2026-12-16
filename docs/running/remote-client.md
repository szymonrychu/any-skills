# Remote client

With `remote.url` set, the data commands and `any-skills mcp` use that instance instead of a local database; the remote decides tenant and groups from your token. The setup (`login`, `ANY_SKILLS_REMOTE__TOKEN`, the example config) is in the [quickstart](../quickstart/remote-client.md); against a local server it is verified there.

```sh ci
(exec env ANY_SKILLS_DATABASE__URL="file:$PWD/running-remote.db" any-skills serve --listen 127.0.0.1:7881 2>/dev/null) &
server=$!
curl -sf --retry 30 --retry-delay 1 --retry-connrefused http://127.0.0.1:7881/readyz
export ANY_SKILLS_REMOTE__URL=http://127.0.0.1:7881
any-skills whoami
kill "$server"
```

The token comes from `ANY_SKILLS_REMOTE__TOKEN` or the `login` cache; `remote.token` in a file is allowed but keep it out of version control.

The cached login is used per request, not once per process: when the access token (Keycloak issues one that lasts a minute) has less than 30 seconds left, the client refreshes it from the refresh token, so a long command or `mcp` keeps working for as long as the identity provider keeps the session. Processes share the cache under a lock file next to it (`tokens.json.lock`), so each refresh token is used once even when several run at the same time. A request answered with 401 is repeated once with a newer token when its body can be replayed. The login ends only when the identity provider refuses the refresh (`invalid_grant`, for example after its idle time): then every call says `login required: run 'any-skills login'`, and the next call after a new `login` works without a restart. `any-skills logout` revokes the refresh token at the identity provider (a warning on stderr if that fails) and deletes it from the cache. A cached token is never sent over cleartext http to a host that is not loopback.

`--tenant` and `ANY_SKILLS_TENANT` apply only to a local database.
