# HTTP API

Served by `any-skills serve` under `/api/v1`, JSON in and out. Without `auth.oidc.issuer` every client is the local principal; with it send `Authorization: Bearer <token>` and, when the token grants several tenants, `X-Any-Skills-Tenant`. JSON bodies are limited to 2 MiB, file bodies to 16 MiB. Field names are those of the domain types (snake case).

Reading a draft is always under `/draft`; the plain `GET /skills/{name}` is the published version.

| Route | Purpose | Success |
|---|---|---|
| `GET /healthz`, `GET /readyz` | liveness, store readiness | 200 |
| `GET /api/v1/whoami` | subject, tenant, groups, admin and the roles held | 200 |
| `GET /api/v1/tenants` | the tenants the caller's groups grant, `{"tenants":[...],"default":""}` (`default` is `tenancy.default_tenant` when granted); needs no `X-Any-Skills-Tenant` and ignores it | 200 |
| `GET /categories`, `POST /categories` | list, create (`{"name"}`) | 200, 201 |
| `PATCH /categories/{name}`, `DELETE /categories/{name}?rev=` | rename (`{"name","rev"}`), delete | 200, 204 |
| `GET /skills?category=&drafts=1` | list; `drafts=1` needs a writer | 200 |
| `GET /skills?q=&limit=` | search | 200 |
| `POST /skills` | create a skill | 201 |
| `GET /skills/{name}?version=` | a published version (0 or none: the current one) | 200 |
| `PUT /skills/{name}` | create or replace the text and publish (`draft_rev`, `note`) | 200 |
| `PATCH /skills/{name}`, `DELETE /skills/{name}?rev=` | change the record, delete | 200, 204 |
| `GET /skills/{name}/versions` | published versions | 200 |
| `GET /skills/{name}/files/{path...}?version=` | a published file, raw bytes | 200 |
| `GET /skills/{name}/draft`, `GET /skills/{name}/draft/changes` | the draft, what a publish would change | 200 |
| `PUT /skills/{name}/draft/outline` | replace the cards from markdown (`file_name`, `markdown`, `draft_rev`) | 200 |
| `POST /skills/{name}/publish`, `POST /skills/{name}/restore` | publish the draft (`draft_rev`, `note`, `override`), load a version into it (`version`, `draft_rev`) | 201, 200 |
| `GET`, `PUT`, `DELETE /skills/{name}/draft/files/{path...}` | read, store (`?draft_rev=&executable=1`, body is the raw bytes), delete (`?draft_rev=`) a draft file | 200 |
| `GET /deleted`, `POST /deleted/{id}/restore` | admin: deleted skills, bring one back (`{"name","category"}`, both optional) | 200 |
| `POST /skills/{name}/cards`, `POST /skills/{name}/cards/tree` | add a card, add a tree (`parent`, `nodes`) | 201 |
| `GET`, `PATCH`, `DELETE /cards/{id}` | read (`{"card","skill"}`), change, delete (`?rev=`) | 200, 204 |
| `POST /cards/{id}/move`, `/split`, `/join`, `/explode` | restructure; each takes the card's `rev` | 200 |
| `GET /graph?drafts=1`, `GET /history?skill=&after=&before=&limit=` | the mention graph, the event log: newest first, or with `after` oldest first to poll without gaps | 200 |
| `POST /repos/scan`, `POST /repos/import` | import from GitHub | 200 |
| `/mcp` | MCP streamable HTTP, same principal | |
| `/t/{tenant}/mcp` | `/mcp` for one tenant, for clients that cannot send the tenant header | |

File answers carry the metadata in the headers `X-Any-Skills-File-Path` (escaped), `-Sha256`, `-Size` (the body's length) and `-Executable`.

Every write with a JSON body must be sent as `application/json` (charset utf-8 only), else 415; the body is one JSON value, unknown fields and trailing data are refused. Writes that a browser marks cross-site or same-site (`Sec-Fetch-Site`), or whose `Origin` is not the host, are refused with 403, so a web page cannot drive a local server. Without `auth.oidc.issuer` the API, `/mcp` and the web UI also answer only to a loopback `Host` (localhost, 127.0.0.0/8, ::1), otherwise 403, against DNS rebinding.

Errors are `{"error": "<message>", "kind": "...", "detail": {...}}`. `kind` is `stale`, `mentioned`, `unknown_skill`, `check`, `subject` (a named missing or taken thing), `refused` (a refusal written for the caller, with its text and kind), `exists` or empty, and `detail` carries the typed error so a client can rebuild it. Codes: 400 invalid input or a failed publish check, 401 unauthenticated, 403 forbidden (also a writer on `/deleted`, and an agent import from an unlisted repository), 404 not found, 409 already exists, stale, mentioned or taken, 413 body too large, 415 not JSON, 501 not implemented, 502 unavailable (GitHub could not answer an import in time, or at all; the text says so and to try again). The text is shown only for the typed errors above and refusals; every other error, 400 included, carries a fixed text.

## Views

A second listener, `views.listen` (default `127.0.0.1:8081`, chart port `views`), serves JSON built from the same data as the web pages, for the agents UI. It authenticates and selects the tenant exactly like `/api/v1` (`Authorization: Bearer`, `X-Any-Skills-Tenant`, the agent header of an agent client) and answers errors in the same form.

| Route | Purpose |
|---|---|
| `GET /views/graph?drafts=` | `{"nodes","edges"}` as `/graph/data`: each node has `id`, `label`, `category`, `description`, `links`, `published`, `changed` and a colour `slot` (`cat-0` to `cat-7`, then `cat-other`, most skills first); each edge `source` mentions `target`. `drafts=true` needs a writer (403 otherwise), lists every live skill and draft mentions, and sets `changed`. |
| `GET /views/home?q=&category=` | the home page: `groups` (category and its `skills`, drafts included for writers), `found` (search hits for `q`), `latest` (the 10 latest publishes, none when `category` is set) and `deleted` (admin only) |
| `GET /views/skill/{name}` | the skill's `name`, `category`, `description`, `trigger`, `version`, `changed` (writers), `mentions_out`, `mentions_in`, `versions` and `history` (newest 100 events), as the caller's role reads them |
| `GET /views/graph-style` | `layout` (`name` and the fcose options, flat), `slots` (slot name to `{fill, border}`, Material 3 colour role names) and `selectors` (`{selector, style}` for nodes and the mention arrows) |
