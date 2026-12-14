# Concepts

**Principal.** The caller of every operation: a subject, a tenant, the groups it belongs to and an admin flag. Locally it is the local principal, which holds every role of the default tenant. Behind OIDC it is built from the token.

**Roles.** `reader`, `writer` and `admin`, granted per tenant by group lists (`readers`, `writers`, `admins` in the `access` block); admins hold every role. `any-skills whoami` and `GET /api/v1/whoami` print the principal with the roles it holds.

**Tenants and access.** The tenant is the isolation boundary. Locally the tenant is `default` (`--tenant` or `ANY_SKILLS_TENANT` selects another). Behind OIDC the tenant and roles come from token groups: `tenancy.tenants[]` grants a tenant to groups and its `access` lists the groups per role. Without a `tenants` list the top-level `access` block applies to the default tenant. See the [configuration reference](reference/config.md).

**One service, four doors.** The engine (local database) and the remote client both implement one `Service` interface, and the CLI, the HTTP API, the MCP server and the web UI call only that interface. With `remote.url` set the CLI and `any-skills mcp` call a remote instance instead of the local database.

**Layered config.** Defaults, then the user file, every `.any-skills/config.yaml` from `$HOME` down to the working directory, `$ANY_SKILLS_DIR`, `--config`, then `ANY_SKILLS_<KEY>` environment variables (`__` between levels, for example `ANY_SKILLS_DATABASE__URL`) and flags.

**Origin.** The code started as a copy of any-sdd v0.8.1; only its service skeleton is kept here.
