# Concepts

**Skill.** A name, a description, an optional trigger line (when to use it), a text, and supporting files. The name is lowercase letters, digits and single hyphens, at most 64 characters. A skill belongs to one category.

**Category.** A named group of skills. Renaming or deleting one is a single change; a category that still holds skills cannot be deleted.

**Cards.** The text of a skill is a tree of cards, one per markdown heading, with the text before the first heading in the top card. The tree is compiled into `SKILL.md` and read back byte for byte, so editing one card never reformats another. A card can be added, changed, moved, split, joined with the card before it, exploded into child cards, and deleted. Cards nest at most six levels deep.

**References.** `[[skill:name]]` in a card mentions another skill. It is stored by id, so a rename does not break it. Agents and exports receive the current name in backticks. Code blocks (except `mermaid` fences, below), inline code and raw HTML are never read as references. The graph is made of these mentions. Mentions are dependencies: the closure of a skill is every published skill it mentions, transitively, dependencies first, each with the bundle image and path that hold it (`GET /api/v1/closure`, MCP `skill_closure`). A closure that reaches a skill without a published version is refused, naming all of them.

**Diagrams.** Inside a ```` ```mermaid ```` fence `[[skill:name]]` and `[[tool:server/name]]` are references too, stored by id and followed on renames. A node whose quoted label is exactly one reference is drawn in the reading form as a rectangle of class `tool` (tools) or a rounded node of class `skill` (skills), whatever bracket shape was written, and the `classDef` lines are added to the fence. References elsewhere in a diagram, such as edge labels, become the bare name.

**Draft and versions.** Editing changes the draft. **Publish** makes the next numbered version of the whole skill (text, files, description, trigger line). Agents read only published versions. Old versions stay and can be loaded into the draft again with restore. A skill without a published version is invisible to readers. Name and category are not versioned: they change for everybody at once.

**Revisions.** Every change names the revision it is based on (a card, the draft or the skill record). A stale change is refused with the current text, so nothing is silently overwritten.

**Deleting keeps everything.** A deleted skill is hidden, but its cards, files and versions stay. An admin sees deleted skills in the web UI and can bring one back, also under another name or category. Agents cannot, not even with admin rights. The data of a tenant that was removed from the config is really deleted only by `any-skills admin tenant-purge`.

**Principal.** The caller of every operation: a subject, a name shown, a tenant, groups and an admin flag. Locally it is the local principal, which holds every role of the default tenant. Behind OIDC it is built from the token. For agents, `auth.agent_clients` and the `X-Any-Skills-Agent` header add which agent is calling, for the history only.

**Roles.** `reader`, `writer` and `admin`, granted per tenant by group lists (`readers`, `writers`, `admins` in the `access` block); admins hold every role. Readers load published skills. Writers edit, publish and import. Admins can also publish over a failed check and bring deleted skills back. `any-skills whoami` and `GET /api/v1/whoami` print the principal with the roles it holds.

**Tenants and access.** The tenant is the isolation boundary. Locally the tenant is `default` (`--tenant` or `ANY_SKILLS_TENANT` selects another). Behind OIDC the tenant and roles come from token groups: `tenancy.tenants[]` grants a tenant to groups and its `access` lists the groups per role. See the [configuration reference](reference/config.md).

**One service, four doors.** The engine (local database) and the remote client both implement one `Service` interface, and the CLI, the HTTP API, the MCP server and the web UI call only that interface. With `remote.url` set the CLI and `any-skills mcp` call a remote instance instead of the local database.

**Layered config.** Defaults, then the user file, every `.any-skills/config.yaml` from `$HOME` down to the working directory, `$ANY_SKILLS_DIR`, `--config`, then `ANY_SKILLS_<KEY>` environment variables (`__` between levels, for example `ANY_SKILLS_DATABASE__URL`) and flags.

**Origin.** The code started as a copy of any-sdd v0.8.1.
