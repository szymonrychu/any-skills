# Changelog

## v0.15.4 - 2026-12-26

### Security

- pgx 5.14.0 fixes three vulnerabilities. With `sslmode=verify-ca` and no root certificate it now verifies the server's host name too, so a `database.url` whose host does not match the certificate fails to connect; set `sslrootcert` to keep the old check. pgx no longer supports PostgreSQL 14.

### Changed

- go-oidc 3.22.0, x/oauth2 0.38.0, x/text 0.45.0, mapstructure 2.6.0, jsonschema-go 0.4.4.
- Web UI: htmx 2.0.11, cytoscape 3.35.1, CodeMirror view 6.44.5.
- Build tools: golangci-lint 2.16.0, goreleaser 2.20.7, syft 1.58.0, helm 3.22.2, node 26.15.1, playwright-core 1.66.1.

## v0.15.3 - 2026-12-26

### Changed

- Go 1.27.5 and go-jose 4.1.9; goldmark 1.8.8, which empties an entity-encoded `javascript:` link that 1.7.13 rendered live.

## v0.15.2 - 2026-12-25

### Changed

- ci: the macOS tests run only on workflow_dispatch or on a pull request labelled `ci-macos`, so a missing macOS runner no longer blocks merges and releases.

## v0.15.1 - 2026-12-25

### Fixed

- MCP tool integer arguments written as `3.0` or `1e2` are accepted (go-sdk 1.9.1).

## v0.15.0 - 2026-12-25

### Added

- MCP at `/t/<tenant>/mcp`: the tenant in the address works like the `X-Any-Skills-Tenant` header, for clients that cannot send one (claude.ai connectors).

## v0.14.0 - 2026-12-20

### Added

- Tenancy follows the any-agents projects feed: console projects become live tenants without a restart. Chart: feed token, with the service account only when the feed is on.

## v0.13.0 - 2026-12-20

### Added

- `GET /api/v1/closure?skill=a&skill=b` and the MCP tool `skill_closure`: the named skills plus every published skill they mention, transitively, dependencies first, with `artifact` and `artifact_path`, `requested` and `required_by` per skill. A skill in the closure without a published version refuses the call with 422, naming every one.
- A registry of the tools of tool servers: `PUT /api/v1/tools/{server}` syncs a server's tools (new ones added, a renamed one keeps its id through `formerly`, the rest marked gone and kept), `GET /api/v1/tools` lists them with the published skills that use each, `POST /api/v1/tools/{server}/{name}/rename` renames one (admin), and the MCP tools `tool_list` and `tool_rename`. A sync needs admin or a token client listed in the new `auth.tool_sync_clients`. Migration 5 adds the tables, so backups are schema 5.
- `[[tool:server/name]]` in skill text: stored by tool id, so a rename shows in every skill (editing form `[[tool:server/name]]`, reading form `` `name` (server) ``, `name (gone)` for a gone tool). A name that is not a live tool is refused with 404. `skill_closure` members carry `tools`, the tools their published version names.
- Publishing a draft that names a gone tool is refused, naming the tools; `tool_list` `used_by` now includes skills whose draft names the tool. A tool rename, sync rename or gone mark makes the exporter rebuild the bundles of the skills that name it.
- References inside `mermaid` fences: `[[tool:server/name]]` and `[[skill:name]]` in a diagram are stored by id and follow renames. A node whose quoted label is one reference reads as a rectangle of class `tool` or a rounded node of class `skill`, with the `classDef` lines added.
- The skill editor completes `[[tool:` with the live tools of the registry (`/skills/suggest?q=tool:...`); a pick inserts `[[tool:server/name]]`.

## v0.12.0 - 2026-12-20

### Changed

- OCI export builds one image per (tenant, category) at `<registry>/<repository>/<tenant>/categories/<category>:d-<12 hex>`, with a directory per current published skill, instead of one image per skill. `artifact` is the bundle reference and the new `artifact_path` is the skill's directory in it. The `SKILL.md` header in the image is normalized to the Agent Skills spec (other keys move into `metadata`), and a skill that cannot be normalized is left out with a warning. A migration clears the stored artifacts so every category is bundled on the first pass; backups are schema 4. See [OCI export](docs/guides/oci-export.md).
- A caller granted several tenants and sending no tenant header now lands in `default_tenant` when it is among the granted ones; without it the request is still refused.

## v0.11.0 - 2026-12-20

### Added

- OCI export: with `export.oci.registry` and `export.oci.repository` set, the server pushes the current published version of every skill as a one-layer image to `<registry>/<repository>/<tenant>/<skill>:v<version>` and stores the digest reference as `artifact` on the version. It is shown on the skill summary and on versions in the API JSON. See [OCI export](docs/guides/oci-export.md). A migration adds `skill_versions.artifact`, so backups are schema 3.

## v0.10.0 - 2026-12-20

### Added

- A Fullscreen button on the graph page: the graph fills the window, Escape leaves it.

## v0.9.0 - 2026-12-19

### Added

- E-paper display mode for the web UI: `?theme=epaper` (kept in the browser under `any.theme.v1`, `?theme=standard` clears it) or a device that asks for more contrast gives black on white, a fixed six-colour palette, 2px borders, no shadows, transitions or opacity states, and the graph uses the same palette with black edges. It replaces the old high-contrast colours.

### Changed

- Denser web UI: the home page drops the duplicate brand heading and the signed-in line, category Rename and Delete sit behind one disclosure per category, skill rows lose their minimum height, the form and side panel width caps are gone, nested cards indent 12px per level, and on the skill page the keyboard help and the New child card form sit behind disclosures and the description and Load when share one paragraph.

## v0.8.0 - 2026-12-19

### Added

- Diagrams on the skill page and the version page: a mermaid code fence in a card is drawn as an SVG diagram in the browser, from the mermaid file served by any-skills itself (no CDN, under the same Content-Security-Policy). The fence text stays in the stored markdown.

### Security

- Keycloak logout now ends access: the CLI login no longer requests `offline_access`, the protected resource metadata and the 401 `WWW-Authenticate` scope no longer advertise it (an offline token survives logout), and the bearer verifier rejects tokens whose `typ` claim is not `Bearer` (an ID token is not an access token).

## v0.7.0 - 2026-12-19

### Added

- Views listener: `GET /views/home?q=&category=` returns what the home page shows (categories with their skills, search hits for `q`, the 10 latest publishes, and the deleted count for an admin) with the same role rules as the page. The page and the view share one builder and the page is unchanged.

## v0.6.0 - 2026-12-19

- Views listener for the agents UI: a second HTTP listener (`views.listen`, default `127.0.0.1:8081`; the chart exposes it as port `views`, `service.viewsPort` 8081, and the Ingress still targets only `http`) behind the same authentication, tenant selection (`X-Any-Skills-Tenant`), agent mapping and error writer as `/api/v1`. `GET /views/graph?drafts=` (nodes with a category colour slot, mention edges; `drafts=true` needs a writer and adds the changed flag), `GET /views/skill/{name}` (record, versions, history, mentions in and out) and `GET /views/graph-style` (colour slots as Material 3 role names, mention arrows, fcose options). The pages and the views share one builder each, and the pages are unchanged.

## v0.5.0 - 2026-12-19

- Skills imported from one GitHub repository link to each other: a mention in the upstream text (`/name`, a `name` skill, `prefix:name`, a link to `name/SKILL.md`, `[[skill:name]]`) becomes a link in the graph and the mention lists whatever order the skills were imported in; the text is not changed.
- Imported skills are read-only: writers cannot edit, rename, move, restore or change the files of one (the refusal says to import again); Publish stays, and only an admin can delete one.
- Breaking: `overwrite` is removed from the import API, the MCP `repo_import` tool, the CLI and the web form. A sync always replaces local edits.
- New `any-skills admin reindex`: re-links imported skills, lists imports edited before this change and keeps each as `<name>-local`.

## v0.4.1 - 2026-12-19

- Web UI: wide tables scroll inside their own box again instead of being clipped (a later `overflow: hidden` overrode the scroll rule); the browser density step now checks that a wide table is scrollable at 360px.

## v0.4.0 - 2026-12-19

- API: `GET /api/v1/tenants` lists the tenants the caller's groups grant and `tenancy.default_tenant` when granted (`{"tenants":[...],"default":""}`). It works without the `X-Any-Skills-Tenant` header, which the other routes need when several tenants are granted. `auth.Verifier.Authenticate` is now `Identify` (verify and map the token) plus `Select`.

## v0.3.0 - 2026-12-19

- Web UI: restyled to the material-you-compact standard of any-agents. Compact space, shape and type tokens, Material 3 colour roles (light, dark, high contrast) from the default seed `#1F6F78`, and Google Sans Flex and Google Sans Code as self-hosted fonts replace Inter and JetBrains Mono. Below 600px the sidebar stacks, tables scroll in their own box, the skill page side panel no longer forces a width and inputs are at least 16px, so a 360px phone shows no horizontal overflow and iOS does not zoom. The editor theme reads its font size, radius and padding from the same tokens. Static files are linked with a content hash (`?v=`), so a changed file is never served stale from the one hour cache. `mise run test:browser` checks no overflow, first row height of 72px or less and input size at 360, 768 and 1280 pixels, and `mise run lint` runs `scripts/check-design.sh` (no hex colour outside `:root`, no px font size in `app.css`).
- `internal/oidcsession`: `Session.IDToken()` gives the ID token of the login (after a refresh, the new one) for server-side use; only a Session from `Current` has it, and it never shows in fmt, slog or JSON output.

## v0.2.0 - 2026-12-16

- Web UI: the identity provider decides how long a login lasts. The session now lives in the database (new table `ui_sessions`, not part of backups) and the cookie is only a random handle; the refresh token is kept and used on use (a request with less than 30 seconds or a quarter of the token lifetime left refreshes, one replica at a time, so refresh-token rotation works). Every refresh reads the ID token again, so a removed group stops working within one token lifetime. A session the identity provider ended (`invalid_grant`, or a refresh answer without an ID token or for another subject) goes to sign in with `next` set to the page the person was on, a POST keeps its text; an identity provider that cannot be reached keeps the session and answers 503 with `Retry-After` after the identity's expiry plus 30 seconds. Several tabs can sign in at once; the tenant choice survives a new sign-in of the same person. Logout revokes the refresh token and ends the identity provider's session through its end session endpoint. Breaking: `ui.session_ttl` is removed (config key, chart value, schema, docs), and the 413 page for a session cookie too large is gone, since groups no longer sit in a cookie. Everybody signs in again once after the upgrade.
- Web UI sessions are robust against a slow identity provider: a refresh whose signing keys arrive late, as a proxy page, cut off or not at all keeps the session and the new refresh token (it used to end the login), the refresh lease now lasts as long as the longest refresh (20 seconds, not 10), saving the refreshed session is time-bound, and logout waits for a refresh in progress before it revokes, so no refresh token is left alive at the identity provider.
- New package `internal/oidcsession` (sealing, manager, refresh, lease, login, logout) that imports nothing from this module; the same files are copied to other repos and this repo holds the reference.
- CLI and `mcp`: the token of `any-skills login` is asked for per request, not once at start, and refreshed when less than 30 seconds are left (under a lock file next to the token cache, so processes sharing the cache use each refresh token once). A long command or `any-skills mcp` over stdio no longer gets 401s after about 90 seconds, a 401 is repeated once with a newer token, and a new `login` or a `logout` in another process is picked up on the next call, and a refresh under the lock file has one time budget of 15 seconds, so other processes do not run into their 30 second lock wait.
- `mcp` with `remote.url` starts without a valid login and answers each call with "login required: run 'any-skills login'" (it used to exit at start, which an MCP client shows only as "connection closed"), and no longer hides the editing tools when the role cannot be read.
- `any-skills logout` revokes the refresh token at the issuer that minted it (RFC 7009) before deleting it; if the issuer cannot be reached it warns and deletes it anyway.
- API and MCP: a 401 for a request that carried a bearer token adds `error="invalid_token"` to `WWW-Authenticate` (RFC 6750), so an MCP client refreshes its token instead of starting a new login. With no token the challenge is unchanged.
- CLI: `any-skills login --device` now sends a PKCE (S256) challenge with the device authorization request and the verifier with the token request, so it works with an identity provider whose client requires PKCE (it failed with "Missing parameter: code_challenge_method"). Refresh is unchanged.

## v0.1.1 - 2026-12-15

- Web UI: the session no longer ends with the ID token (an identity provider such as Keycloak issues one that lasts 60 seconds, which made every POST after a minute fail with a bare "unauthenticated" and lose the typed text). New `ui.session_ttl` (default `8h`, at least `5m`, at most `24h`): the session and the tenant choice last that long from sign-in. The ID token is still fully verified at sign-in; there is no refresh token and no renewal. A group removed in the identity provider keeps working in the web UI until the session ends; API and MCP bearer tokens are unchanged.
- Web UI: a POST whose session has ended answers 401 with a page that says the sign-in ended and nothing was saved, a link that signs in in a new tab and a "Send again" button that posts the same fields to the same path, byte for byte, and only as the same login in the same tenant (a sealed hidden field is checked before the handler runs; otherwise nothing is saved and the text is kept). The page is `no-store`. The fields are shown only when the request passed the CSRF check; a file upload is not kept. htmx requests show the page too.
- Web UI: a login in several tenants that has not chosen one gets a page with a button per tenant instead of a 403, and the header picker no longer shows a tenant as chosen when none is. A login in no tenant gets a 403 that says so. API and MCP are unchanged.

## v0.1.0 - 2026-12-15

First release of any-skills: skills for AI agents from one Go binary (HTTP API, MCP server, web UI and CLI) over SQLite or Postgres, with OIDC sign-in and tenants from groups. The service skeleton (config, auth, tenants, migrations, backup, chart, CI, release) comes from any-sdd v0.8.1.

- Skills: categories, skills with a draft and numbered published versions, supporting files, `[[skill:name]]` mentions with a graph, history, and deletion that keeps cards, files and versions (an admin brings a skill back).
- Cards: a skill's text is a tree of cards, one per heading. Update, rename, move, split, join, explode, delete, add and tree add keep every byte nobody edited, and the tree reads back the same after compile and parse. Every save names the revision it is based on. `card_tree_add` checks a whole batch once and names the first failing card. An outline import replaces the cards (new ids) and raises the revision when the description changes.
- Publish check: SKILL.md, text files, description and trigger line are scanned for keys, tokens, passwords in URLs, secret-looking values and invisible characters; a refusal names file, line and kind, never the text. Only an admin session can publish over it.
- MCP: getting tools for readers (`category_list`, `skill_list`, `skill_search`, `skill_get`, `file_get`, `graph`, `history`) and editing tools for writers (skills, cards, files, categories, outline, publish, `repo_scan`, `repo_import`); the server instructions list the published skills by category within `server.instructions_limit`. Agents see only published text. Agent clients (`auth.agent_clients`) name the agent with `X-Any-Skills-Agent`.
- Import from GitHub at a version: scan resolves a tag, branch or commit to a sha, import uses that sha byte for byte with its executable flags; importing again updates and keeps what was changed here unless `overwrite` is set. Agents import only from `import.agent_repos` and never by a raw commit sha. New refusal kind `unavailable` (HTTP 502) for GitHub's rate limit, timeouts and 5xx answers.
- Web UI: skill page with cards (drag and drop posts the card it goes after; split offsets count a line break as one character), side panel, files, publish check, versions, download, graph, history, import page and the admin page of deleted skills. Uploads are bounded at 16 MiB and checked before storing; files are served as text/plain or as attachments, never as pages; a file path whose first folder starts with a drive letter and a colon is refused.
- CLI: `skill list|get|put|publish|export|delete|versions|restore|scan|import`, `category list|create|rename|delete`, `admin export|import|tenant-purge <name> [--yes]`, `serve`, `mcp`, `migrate`, `login`, `logout`, `whoami`, `config`, `version`. `export` writes only inside its target folder and refuses an existing one without `--overwrite`; `put` of a folder undoes its own file changes when the publish is refused; errors print the typed text only.
- Documentation of the service, generated CLI, config and API references, quickstarts that run in CI, and a Helm chart published to ghcr with the container image and release zips.
