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
| `/skills/{name}` | the skill as a tree of cards; readers see the published text, writers can edit (see below) |
| `/skills/{name}/changes` | what a publish would change, with the publish check; admins can publish over it |
| `/skills/{name}/versions` | published versions, view one, load it into the draft |
| `/graph` | all skills and their mentions as a graph |
| `/history` | who changed what, and when |
| `/import` | scan a GitHub repository at a version, pick skills, import |
| `/deleted` | admins only: deleted skills and a button to bring each back |

Pages are server-rendered and work without JavaScript, except drag and drop, the graph and the rich editor.

### Editing cards

On a skill page a writer sees the actions of each card:

- **Edit**: title and markdown text in a form; Save, or Cancel.
- **Up, Down, In, Out**: move the card among its siblings, make it the last child of the sibling before it, or lift it out to follow its parent. A button appears only where the move is possible.
- **Split**: in the edit form; the text is cut at an offset and the rest becomes a new card after this one. The no-script form has an Offset field (characters from the start of the text, a line break counts one) and a title for the new card; in a browser with scripts the offset is the cursor.
- **Join into the card before**: merge this card into its previous sibling.
- **Explode headings into cards**: turn the headings inside the text into child cards.
- **Add child**: a title for a new child card.
- **Delete**: with a confirmation that names how many cards below go with it.

The top card cannot be moved, joined, split or deleted. With scripts, keys on a focused card: up and down arrows move between cards, Enter edits, Ctrl with the arrows moves the card; dragging a card onto the upper or lower half of another places it before or after, onto its right third makes it the last child (drag and drop needs JavaScript; the buttons do not).

Every save carries the revision it is based on. If the card changed in the meantime, a "Nothing was saved" page shows what happened and keeps your text in a form, so you can save it on top of the current text or go back.

```sh ci
export ANY_SKILLS_DATABASE__URL="file:$PWD/web-ui.db"
(exec any-skills serve --listen 127.0.0.1:7882) &
server=$!
curl -sf --retry 30 --retry-delay 1 --retry-connrefused http://127.0.0.1:7882/readyz
curl -sf http://127.0.0.1:7882/ | grep -q 'any-skills'
kill "$server"
```

For a shared deployment use [`examples/oidc`](../../examples/oidc/config.yaml) and put TLS in front.
