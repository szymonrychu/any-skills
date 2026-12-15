# Memory

Non-obvious decisions, newest last. Each entry: date, decision, why.

- 2026-12-15: the code is copied from any-sdd v0.8.1 (50e2f9a) without its domain (specs, documents, tasks, edges, approvals, cards, decisions), the agent skill and the any-rag push; the entries below are the any-sdd decisions that still apply.
- 2026-12-15: `skills.Service` has `Roles` only; whoami is the `skills.Whoami` response (principal plus roles), served at `/api/v1/whoami` and offered by the remote client. Why: roles are the one thing every door needs before a domain exists.
- 2026-12-15: the unused linter bans dead code, so helpers of the old domain (request decoding, enum schemas, markdown rendering, duration decoding, per-role engine guards) were removed, not kept; later tasks add them back with their first user.
- 2026-12-15: migration 00001 is a no-op placeholder (`SELECT 1;`); the first schema replaces it. The store backup machinery stays and is tested on scratch tables because the schema is empty.
- 2026-12-15: `engine.RequireAdmin` checks admin by group against each access block; `Resolve` sets `Admin` from the top-level block only, which let a non-admin tenant block pass.
- 2026-12-08: CI installs tools through jdx/mise-action and runs mise tasks, so local and CI toolchains match; gitleaks runs as the pinned CLI from mise, not gitleaks-action (needs a license key for organisations).
- 2026-12-08: version defaults come from runtime/debug.ReadBuildInfo when ldflags are absent, so `go install` builds report something useful.
- 2026-12-08: `cli.ExitCode` maps `*ConfigError` (78) and `*UsageError` (2) through errors.As; every config decode and validation failure wraps `config.ErrInvalid`.
- 2026-12-08: `Validate` (run by `Load`) does not check `server.roles`; only `ValidateServe` does, so client commands never fail on a role they do not use.
- 2026-12-08: the default `database.url` is empty in `Default()` and derived from `data_dir` after the merge when the user set none and the driver is sqlite; an explicit url never moves. `DatabaseFor` is the only place a per-tenant sqlite file is derived.
- 2026-12-08: migrations are forward-only (no Down sections), one directory per dialect. The package keeps the SQLite sidecar lock, busy retry and file-URI path handling, because concurrent `any-skills mcp` stdio starts on one tenant file are a real case.
- 2026-12-08: `ANY_SKILLS_TENANT` overrides `--tenant`, so an operator's environment cannot be silently bypassed by a script flag. The local tenant is checked against the tenant pattern as a usage error, because it becomes a SQLite file name and a Postgres tenant_id.
- 2026-12-08: generated docs (`docs/reference`) are gated by `TestGeneratedDocsUpToDate` and the docs job; the config schema is generated from the config types with invopop/jsonschema, so neither drifts by hand edits.
- 2026-12-08: internal/api registers routes through one generic `handle` (size limit, auth, service call, JSON) instead of per-handler methods.
- 2026-12-08: the stdio MCP transport drains on EOF: the SDK closes the connection when stdin ends, so in-flight handlers would lose their responses; the wrapper holds EOF until every request read has been answered.
- 2026-12-08: MCP tool inputs are own structs with omitempty: the go-sdk marks every field without omitempty as required in the schema. MCP errors keep their detail only for invalid input and conflict; every other error maps to a fixed word, unknown ones to "internal error", so store text never reaches clients.
- 2026-12-08: `internal/auth` derives tenants only from groups (`tenancy.tenants`), never from a tenant claim.
- 2026-12-08: the store is one package for both dialects: each statement is written once with `?` placeholders and `Tx.rewrite` numbers them as `$n` for Postgres.
- 2026-12-08: CLI login: the browser loopback flow is the default and `--device` selects the device grant. The token cache is keyed by remote.url; a refresh that fails for any reason other than invalid_grant is a hard error, never a silent fallback to unauthenticated requests.
- 2026-12-08: `serve` reads tenants once at start and applies the local tenant only without an issuer.
- 2026-12-08: the web UI login requests scopes openid and profile only (groups come from the configured claim); a sealed session cookie over 4000 bytes is refused with a 413 page. Fonts are vendored woff2 subsets with their OFL texts.
- 2026-12-08: the chart runs `migrate` in an initContainer only for Postgres (`migrate.enabled`), sets `enableServiceLinks: false` (injected service-link variables made the config loader warn) and carries the `org.opencontainers.image.source` annotation so ghcr links the package to the repo.
- 2026-12-09: docs are tested: every ```sh ci block runs verbatim in CI via `mise run docs:quickstart`, so quickstarts never rot.
- 2026-12-09: `mise run licenses` ignores github.com/segmentio/asm by name: its license is MIT-0, which go-licenses does not classify. check-hygiene.sh skips only vendored web assets whose third-party URLs are not ours to fix.
- 2026-12-12: admin export/import use a tar.gz of NDJSON rows per table with a manifest first; import accepts only the schema version of the running binary.
- 2026-12-15: card operations deviate from the C4 table to keep bytes nobody edited (owner decision 98): a moved card keeps Heading, Lead and Tail, and on a depth change its branch's heading lines get one `#` more or fewer per level (generated only outside 1 to 6), so move and move back is exact; split keeps the cut's blank lines on the first card and gives the new card the old tail; join reuses source blank lines and tails; add puts back a card with source fields unchanged. Split then join cannot be exact, as join keeps the title as a paragraph. Not guaranteed: nesting on re-import, since Compile writes a generated heading at the card's depth whatever its parent's source level.
