# Remote client

With `remote.url` set, the data commands and `any-sdd mcp` use that instance instead of a local database; the remote decides tenant and groups from your token. The setup (`login`, `ANY_SDD_REMOTE__TOKEN`, the example config) is in the [quickstart](../quickstart/remote-client.md); against a local server it is verified there.

```sh ci
(exec env ANY_SDD_DATABASE__URL="file:$PWD/running-remote.db" any-sdd serve --listen 127.0.0.1:7881 2>/dev/null) &
server=$!
curl -sf --retry 30 --retry-delay 1 --retry-connrefused http://127.0.0.1:7881/readyz
export ANY_SDD_REMOTE__URL=http://127.0.0.1:7881
any-sdd whoami
any-sdd history
kill "$server"
```

The token comes from `ANY_SDD_REMOTE__TOKEN` or the `login` cache; `remote.token` in a file is allowed but keep it out of version control. `--tenant` and `ANY_SDD_TENANT` apply only to a local database.
