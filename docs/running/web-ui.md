# Web UI

The `ui` role (on by default: `server.roles` is `api,mcp,ui`) serves a server-rendered browser UI on the same listener as the API, at `/`. It needs no JavaScript build.

## Sign-in

- Without `auth.oidc.issuer` the UI runs as the local principal and `serve` binds loopback only.
- With an issuer the UI signs users in with the OIDC code flow. `serve` then requires `auth.oidc.client_id` (a public client whose redirect URI is `<server.public_url>/auth/callback`), `server.public_url` and `ui.session_key` (at least 32 characters, from `ANY_SKILLS_UI_SESSION_KEY`).
- The session is an encrypted cookie keyed by `ui.session_key`: no server state, no refresh. It lasts until the ID token expires, then the user is sent to sign in again. Changing the key signs everybody out. Scopes are `openid` and `profile`; groups come from `auth.claims.groups`, so a user with very many groups can overflow the cookie (the login fails with a 413 page).
- A user in several tenants gets a tenant picker in the header; roles per tenant decide what works, see [OIDC and tenants](../guides/oidc-and-tenants.md). Every POST carries a CSRF token and the UI sends `Referrer-Policy: no-referrer`.

## Pages

| Path | Shows |
|---|---|
| `/` | categories, search, skills with an unpublished-changes mark, latest publishes |
| `/skills/new` | create a skill, or import one markdown file |
| `/skills/{name}` | the skill as cards (writers edit, readers see the published text); side panel with files, mentions and settings |
| `/skills/{name}/changes` | what a publish would change, with the publish check; admins can publish over it |
| `/skills/{name}/versions` | published versions, view one, load it into the draft |
| `/graph` | all skills and their mentions as a graph |
| `/history` | who changed what, and when |
| `/import` | scan a GitHub repository at a version, pick skills, import |
| `/deleted` | admins only: deleted skills and a button to bring each back |

```sh ci
export ANY_SKILLS_DATABASE__URL="file:$PWD/web-ui.db"
(exec any-skills serve --listen 127.0.0.1:7882) &
server=$!
curl -sf --retry 30 --retry-delay 1 --retry-connrefused http://127.0.0.1:7882/readyz
curl -sf http://127.0.0.1:7882/ | grep -q 'any-skills'
kill "$server"
```

For a shared deployment use [`examples/oidc`](../../examples/oidc/config.yaml) and put TLS in front.
