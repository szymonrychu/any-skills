# any-skills

Skills for AI agents, served from one Go binary: a web UI to write them, an MCP server so agents can load them, an HTTP API and a CLI, over SQLite or Postgres, with OIDC sign-in and tenants from groups.

A skill is what Claude Code and other agents know as a `SKILL.md`: a name, a description, a text of instructions, and optional supporting files such as scripts. any-skills keeps the skills of a team in one place, versions them, lets skills point at each other, and hands the published text to an agent exactly when the agent asks for it.

## Install

`go install github.com/szymonrychu/any-skills/cmd/any-skills@latest`, a release zip, or the container image `ghcr.io/szymonrychu/any-skills`. See [install](docs/running/install.md).

## Try it

```sh
any-skills category create git
any-skills skill put commit-messages ./commit-messages --category git
any-skills skill list
any-skills serve        # API, MCP and web UI on 127.0.0.1:8080
```

## How agents get skills (MCP)

An agent connects to `/mcp` (or to `any-skills mcp` over stdio). The server sends instructions that tell the agent to load the skill that fits its task, and a short list of the published skills grouped by category. The agent then calls `skill_get`.

The tools come in two sets. A reader sees only the **getting tools**: `category_list`, `skill_list`, `skill_search`, `skill_get`, `file_get`, `graph` and `history`. A writer also sees the **editing tools**: skills, cards, files, categories, publish and import from GitHub. An agent login that should only read skills is given the reader role and never sees the editing tools; the server refuses them as well if they are called by name. Details: [agents guide](docs/guides/agents.md).

Agents never receive a draft. They get the published version, with every reference to another skill written as its current name in backticks.

## Multi-tenancy

Everything belongs to one tenant: skills, categories, cards, files, versions, references and the graph. Nothing crosses tenants. Locally the tenant is `default`; behind OIDC the tenant and the role in it (reader, writer, admin) come from the groups in the token. See [OIDC and tenants](docs/guides/oidc-and-tenants.md).

## Categories and the graph

Every skill is in one category (`git`, `ops`, ...). Renaming a category moves its skills at once. Skills mention each other with `[[skill:name]]`; the web UI shows all skills and their mentions as a graph. A skill that another skill mentions cannot be deleted until the mention is gone.

## Editing as cards

A skill's text is a tree of cards, one per heading, in the web UI, in MCP and in the HTTP API. You add, edit, move, split, join and explode cards, and the text is compiled back into `SKILL.md` byte for byte: a text that is only read and published again does not change. Every save names the revision it is based on, so two editors, or an agent and a person, never overwrite each other: the later one is told the current text and tries again.

Edits go to a draft. Agents see them only after **publish**, which makes the next numbered version. Older versions stay and can be loaded into the draft again. Deleting a skill keeps its cards, files and versions, and an admin can bring it back in the web UI.

## Import from GitHub

Skills can be imported from a public GitHub repository at a tag, branch or commit, from the web UI, MCP (`repo_scan`, `repo_import`) and the CLI (`skill scan`, `skill import`). A scan resolves the version to a commit sha and lists the skills with a status for each (new, unchanged, update, edited, taken, blocked). The import then uses that sha, never the version again, so a tag that moves cannot change what lands. A skill imported from a repository remembers where it came from; importing a newer version updates it, and refuses to replace text that was changed here unless told to. See [import from GitHub](docs/guides/github-import.md).

## Configuration

The full list is the generated [configuration reference](docs/reference/config.md). Two keys matter for agents:

- `auth.agent_clients`: token clients (the `azp` claim) that run agents, as client id to the name shown, for example `agent-proxy: agents`. Only for those clients is the `X-Any-Skills-Agent` header read; it names the agent in the history and never changes tenant, groups or role.
- `import.agent_repos`: the repositories an agent may import from: `owner/name`, `owner/*` or `*`. Empty means agents import from none. People in the web UI and the owner's own login are not limited, so a page or issue that an agent reads cannot make it import from a repository the owner did not list.

## The publish check

Before a version is published, SKILL.md, every text file, the description and the trigger line are scanned for what should not be published: private keys, tokens of common services, passwords in URLs, secret-looking values and invisible characters. A refusal names the file, the line and the kind, never the text. An admin can publish over it in the web UI. See [publish check](docs/guides/publish-check.md).

## Documentation

- [Concepts](docs/concepts.md)
- [Quickstarts](docs/quickstart/local-cli.md): local CLI, MCP over stdio, service and container, remote client
- [Running it](docs/running/README.md) and the guides: [agents](docs/guides/agents.md), [import from GitHub](docs/guides/github-import.md), [publish check](docs/guides/publish-check.md), [OIDC and tenants](docs/guides/oidc-and-tenants.md), [operations](docs/guides/operations.md)
- References: [CLI](docs/reference/cli/any-skills.md), [configuration](docs/reference/config.md), [HTTP API](docs/reference/api.md)

## Development

`mise install`, then `mise run lint` and `mise run test`. See [AGENTS.md](AGENTS.md).

Licensed under the Apache License 2.0; see [LICENSE](LICENSE).
