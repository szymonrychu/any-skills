# Web UI

The `ui` role (on by default: `server.roles` is `api,mcp,ui`) serves a server-rendered browser UI for the same data as the CLI, on the same listener as the API, at `/`. It needs no JavaScript build; the graph page draws with a vendored cytoscape and cytoscape-dagre.

## Sign-in

- Without `auth.oidc.issuer` the UI runs as the local principal and `serve` binds loopback only.
- With an issuer the UI signs users in with the OIDC code flow. `serve` then requires `auth.oidc.client_id` (a public client whose redirect URI is `<server.public_url>/auth/callback`), `server.public_url` and `ui.session_key` (at least 32 characters, from `ANY_SKILLS_UI_SESSION_KEY`).
- The session is an encrypted cookie keyed by `ui.session_key`: no server state, no refresh. It lasts until the ID token expires, then the user is sent to sign in again. Changing the key signs everybody out. Scopes are `openid` and `profile`; groups come from `auth.claims.groups`, so a user with very many groups can overflow the cookie (the login fails with a 413 page).
- A user in several tenants gets a tenant picker in the header; roles per tenant decide which buttons work, see [OIDC and tenants](../guides/oidc-and-tenants.md). Every POST carries a CSRF token and the UI sends `Referrer-Policy: no-referrer`.

## Pages

| Path | Shows |
|---|---|
| `/specs` | spec list with status and progress; `/specs/new` creates one |
| `/specs/{name}` | one spec: documents and versions, tasks, status; `/edit` edits it and has the status buttons |
| `/specs/{name}/docs/{kind}` | a document body (`?version=N`, `/versions` lists them, `/edit` saves a new version, except for `plan`: its `/edit` and save redirect (303) to `/specs/{name}/outline/plan`, since a plan is authored as cards); bodies render as Markdown (GitHub flavour: tables, strikethrough, autolinks, task lists; raw HTML is dropped) |
| `/specs/{name}/outline/{kind}` | the card editor: the tree laid out right and down with connector lines, the path to the active card highlighted; icons on the active card add a child or a card below, split, join, focus the branch and delete; `/doc` is the document view with the publish form |
| `/specs/{name}/approvals` | the review page of a spec, also reachable as `/specs/S-<n>/approvals`: links to its documents, its open decisions with answer forms, the answered ones, then the approve or reject form (approvers). Open decisions do not block approval. The spec page button shows how many are open |
| `/specs/{name}/decisions/{id}` | POST only: answers a decision (`chosen`, `note`, CSRF token) and returns to the page the form was on; needs the write role |
| `/specs/{name}/graph` | deliverable graph, blocked nodes marked, with the Mermaid text |
| `/tasks`, `/tasks/{id}` | tasks filtered by spec, status, assignee, blocked; create, edit, status, edges |
| `/history` | the event log, filtered by spec or task |

A line `[[decision:<id>]]` in a published document or in the document view of a card tree shows as the decision block: the question, its options with the recommended one marked, and the current answer with who gave it and when (a form to answer while open, "Change answer" once answered). The stored text keeps the line. With `server.public_url` set and the `ui` role on, the MCP instructions name the review address, so agents can hand the owner the link.

Status buttons offer only the allowed transitions, and review to approved only happens through approvals.

```sh ci
export ANY_SKILLS_DATABASE__URL="file:$PWD/web-ui.db"
(exec any-skills serve --listen 127.0.0.1:7881) &
server=$!
curl -sf --retry 30 --retry-delay 1 --retry-connrefused http://127.0.0.1:7881/readyz
curl -sf http://127.0.0.1:7881/specs | grep -q 'Specs'
curl -sf http://127.0.0.1:7881/history >/dev/null
kill "$server"
```

For a shared deployment use [`examples/oidc`](../../examples/oidc/config.yaml) and put TLS in front.
