# Web UI

The `ui` role (on by default: `server.roles` is `api,mcp,ui`) serves a server-rendered browser UI on the same listener as the API, at `/`. Building the binary needs no JavaScript tooling: the one bundled script, the card editor, is committed (see [Card editor](#card-editor)).

## Sign-in

- Without `auth.oidc.issuer` the UI runs as the local principal and `serve` binds loopback only.
- With an issuer the UI signs users in with the OIDC code flow. `serve` then requires `auth.oidc.client_id` (a public client whose redirect URI is `<server.public_url>/auth/callback`), `server.public_url` and `ui.session_key` (at least 32 characters, from `ANY_SKILLS_UI_SESSION_KEY`).
- How long a login lasts is decided by the identity provider (Keycloak), never by any-skills: there is no session lifetime setting. The cookie is only a random handle (HttpOnly, Secure on https, SameSite=Lax; its 400 day age is the browser maximum and means nothing). The session itself lives in the database (table `ui_sessions`, outside backups), sealed under `ui.session_key`: the refresh token, the ID token and the identity. So a restart loses nothing, every replica sees one session, and changing the key signs everybody out.
- A request that finds less than 30 seconds (or a quarter of the token lifetime, if less) left refreshes the tokens, one replica at a time; nothing refreshes in the background, so an unused session ends by the identity provider's own idle time. Every refresh reads the ID token again, so a group removed at the identity provider stops working within one token lifetime. A refresh answer without an ID token, for another `sub`, or that cannot be mapped ends the session. Scopes are `openid` and `profile`; groups come from `auth.claims.groups` and no longer sit in a cookie, so any number fits.
- When the identity provider ends the session (`invalid_grant`), a GET goes to sign in with `next` set to the page the person was on (for an htmx request, the page named by `HX-Current-URL` on this site); with the identity provider's session still alive that is invisible. When the identity provider cannot be reached, the session is kept and the current identity is used until its expiry plus 30 seconds; after that the answer is 503 with `Retry-After: 5` and a page saying the sign-in is kept. Several tabs may sign in at once.
- Logout (a POST with the CSRF token) revokes the refresh token, deletes the session and sends the browser to the identity provider's end session endpoint with `id_token_hint`, through a small page of this site that navigates there (a form POST redirected to another origin is blocked by `form-action 'self'`).
- A user in several tenants who has not chosen one gets a page with one button per tenant (and a picker in the header afterwards); a login in no tenant gets a 403 that says so. The choice is kept in a cookie bound to the login and survives a new sign-in of the same person; another person signing in starts without one.
- A POST whose session has ended, or whose renewal is failing (503), (a form left open) is not lost: the answer is a 401 page (`Cache-Control: private, no-store`) that says the sign-in ended and nothing was saved, names the login and tenant the text was typed in, and has a link that signs in in a new tab and a "Send again" button that posts the same fields to the same path. The fields are shown only when the request passed the CSRF check; a file upload is not kept. The database keeps an ended session for 24 hours only so the page can name the login and tenant; an ended session never authenticates anything. For a 503 the page says the sign-in is kept and offers Send again without signing in. A hidden sealed field ties the resend to that login, tenant and path: sent as another login, in another tenant, with no tenant chosen, or with a broken or old field, nothing is saved and the page comes back with the text kept and what to do. If the old session cannot be read, there is no Send again button and the text is shown read-only to copy. A kept form can be sent again for 24 hours, and sending it twice saves it twice.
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
| `/import` | writers and admins: scan a GitHub repository at a version, pick skills, import (see [Import from GitHub](../guides/github-import.md#in-the-web-ui)) |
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

### The side panel, files, publishing and versions

Next to the cards, a writer sees a panel:

- **Settings**: name, category, description and trigger line. Name and category change at once for everybody; description and trigger line belong to the draft. A rename leads to the new address. A save based on an old revision changes nothing and shows both values.
- **Mentions** and **Mentioned by** (a card title, or `published version N`), the **files** of the draft with size and an executable mark, an upload form (a new path, or an existing one to replace it), the executable toggle and delete. An upload is bounded at 16 MiB (the limit of a skill) and checked (path, case twins, room) before anything is stored.
- **Replace the draft** with an uploaded `.md` or `.markdown` file, **Download** of the published `SKILL.md`, and **Delete** (refused with the list of skills that mention it).

Files are served as text or as downloads, never as pages: text (valid UTF-8) is sent as `text/plain` whatever its name, so HTML and SVG show as source; anything else is an attachment of type `application/octet-stream`. Every response carries `X-Content-Type-Options: nosniff`.

The changes page lists the diff of `SKILL.md`, the files and fields that changed and the findings of the publish check (file, line and kind, never the text). A refused publish shows the same list. Only an admin sees the checkbox "Publish over the check", in the web UI and the HTTP API only; the version and the history then say `published over the check`. Restoring a version makes it the draft and leads to the changes page. Bringing back a deleted skill (`/deleted`) is for admins only, in the web UI and the HTTP API, never over MCP and never for an agent login.

### Import from GitHub

`/import` (and the `Import` entry in the navigation, for writers and admins) scans a public GitHub repository at a tag, branch or commit, lists its skills with a status each (`new`, `update`, `edited`, `unchanged`, `taken`, `blocked`), and imports the ones you pick. An imported skill's page shows where it came from, with a link to `github.com/<repo>/tree/<sha>/<path>`, and `Look for another version`. People may import from any public repository and may give a commit sha (the scan says it is taken as given and may come from a fork); the publish check applies and only an admin publishes over it. A slow GitHub gives `GitHub did not answer in time; try again` with the form kept. The whole flow, its limits and the API are in [Import from GitHub](../guides/github-import.md#in-the-web-ui).

```sh ci
export ANY_SKILLS_DATABASE__URL="file:$PWD/web-ui.db"
(exec any-skills serve --listen 127.0.0.1:7882) &
server=$!
curl -sf --retry 30 --retry-delay 1 --retry-connrefused http://127.0.0.1:7882/readyz
curl -sf http://127.0.0.1:7882/ | grep -q 'any-skills'
kill "$server"
```

## Card editor

Editing a card opens a markdown editor (CodeMirror 6) in place of the plain text area:

- Headings, emphasis, code, lists and quotes look as they will read; their markers show only on the line with the cursor.
- A reference to another skill is written `[[skill:name]]` and shows as a chip. Type `[[` (or press the toolbar's Skill button) to pick a skill from a list by keyboard or mouse; the pick inserts `[[skill:name]]`. References follow renames, and on the rendered card each one is a link. There is no completion inside code, HTML or after a backslash.
- The toolbar has Bold (Ctrl+B), Italic (Ctrl+I), Code (Ctrl+E), List, Link (Ctrl+K) and Skill. Tab leaves the editor, so the page stays usable from the keyboard.
- Split cuts the text at the cursor.
- The editor never changes bytes you did not edit: line endings (CRLF, LF or mixed), tabs, trailing spaces and invisible characters stay as they are, and saving without an edit changes nothing.

With JavaScript off, or if the editor cannot start, the plain text area works the same way: Save, and Split with an offset typed by hand. The editor runs under the same Content Security Policy as every page (no inline script or style).

The bundle `internal/web/static/editor.min.js` is built from `tools/editor` with the versions locked in `tools/editor/package-lock.json`; `editor.VERSION` lists every bundled package and the bundle's sha256, and `editor.LICENSE` holds their licences (the build fails on any licence but MIT). Rebuild it after changing `tools/editor/src`:

```sh
mise run editor:build
```

The browser tests start `any-skills serve` on SQLite, fill it through the API and drive the skill and graph pages in Chromium, Firefox or WebKit; the import pages are driven on a second server, `tools/browserfake`, which serves a made-up repository in place of GitHub, so no test touches the network (`npx playwright-core install <browser>` in `tools/editor` first):

```sh
BROWSER=firefox mise run test:browser
```

One step runs in Chromium and WebKit only: pasting text with CR bytes. Firefox ignores the clipboard data of a synthetic paste event, and the test driver cannot put CR bytes on the system clipboard, so the step cannot be driven there.

For a shared deployment use [`examples/oidc`](../../examples/oidc/config.yaml) and put TLS in front.
