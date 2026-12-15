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
| `/` | the signed-in subject, the tenant and the roles held |

### The side panel, files, publishing and versions

Next to the cards, a writer sees a panel:

- **Settings**: name, category, description and trigger line. Name and category change at once for everybody; description and trigger line belong to the draft. A rename leads to the new address. A save based on an old revision changes nothing and shows both values.
- **Mentions** and **Mentioned by** (a card title, or `published version N`), the **files** of the draft with size and an executable mark, an upload form (a new path, or an existing one to replace it), the executable toggle and delete. An upload is bounded at 16 MiB (the limit of a skill) and checked (path, case twins, room) before anything is stored.
- **Replace the draft** with an uploaded `.md` or `.markdown` file, **Download** of the published `SKILL.md`, and **Delete** (refused with the list of skills that mention it).

Files are served as text or as downloads, never as pages: text (valid UTF-8) is sent as `text/plain` whatever its name, so HTML and SVG show as source; anything else is an attachment of type `application/octet-stream`. Every response carries `X-Content-Type-Options: nosniff`.

The changes page lists the diff of `SKILL.md`, the files and fields that changed and the findings of the publish check (file, line and kind, never the text). A refused publish shows the same list. Only an admin sees the checkbox "Publish over the check", in the web UI and the HTTP API only; the version and the history then say `published over the check`. Restoring a version makes it the draft and leads to the changes page. Bringing back a deleted skill (`/deleted`) is for admins only, in the web UI and the HTTP API, never over MCP and never for an agent login.

```sh ci
export ANY_SKILLS_DATABASE__URL="file:$PWD/web-ui.db"
(exec any-skills serve --listen 127.0.0.1:7882) &
server=$!
curl -sf --retry 30 --retry-delay 1 --retry-connrefused http://127.0.0.1:7882/readyz
curl -sf http://127.0.0.1:7882/ | grep -q 'any-skills'
kill "$server"
```

For a shared deployment use [`examples/oidc`](../../examples/oidc/config.yaml) and put TLS in front.
