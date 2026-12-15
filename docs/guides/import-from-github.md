# Import from GitHub

any-skills imports skills from a public GitHub repository at one version: a tag, a branch or a commit. A skill is a folder with a `SKILL.md`; every other file under it comes along, byte for byte, with its executable flag. Skills land as drafts, in a category made from the folder above them (or the repository's name), and are published only when you ask for it.

The import has two steps, over MCP (`repo_scan`, `repo_import`) and the HTTP API (`POST /api/v1/repos/scan` and `/repos/import`):

1. Scan. Give `repo` (`owner/name` or its GitHub web address), `version` and, to narrow it, `folder`. The answer holds the full commit sha and, for each skill, a status: `new`, `unchanged`, `update`, `edited` (changed here since it was imported), `taken` (another skill has the name) or `blocked` (with the reason). A scan changes nothing.
2. Import. Give the same `repo` and `version`, the `sha` of the scan and the skills to import by `path`. The sha is imported as it is and the version is never resolved again, so a tag that moved after the scan cannot slip in. Each skill is imported or refused on its own; the result says why.

Importing again updates a skill found by repository and path. It keeps the local name, trigger line and category, replaces the text and files, and leaves older versions as they are. A skill changed here since the last import is refused unless its pick sets `overwrite`. A name that is taken is refused unless the pick gives another `name`. With `publish` the skills are published after the normal publish check; one that fails the check stays a draft and the reason says so.

A SKILL.md whose header is not strict YAML is kept byte for byte and read line by line, with a note; only a header with a broken structure is refused.

## Who may import

The web UI, the CLI and the owner's own login over MCP import from any public repository. An agent (a login whose OIDC client is listed in `auth.agent_clients`) may import over MCP only from the repositories the owner lists in `import.agent_repos`; any other repository is refused before a single request goes to GitHub. Entries are lower case: `owner/name`, `owner/*` (every repository of that owner) or `*` (any public repository). An empty list refuses agents everything. The list lives in the config, where a page or an issue an agent reads cannot change it.

```yaml
import:
  agent_repos:
    - example-org/skills
    - another-org/*
```

The list is read from the config; check it before starting the server:

```sh ci
any-skills config validate
```

## Limits

At most 64 MiB compressed, 256 MiB unpacked and 50,000 entries per archive, 500 skills per import, 512 files and 16 MiB of files per skill. A scan or import takes at most 50 seconds in all, waiting for the one fetch at a time included; past 45 seconds no further skill is started and the rest says `not reached in time; run the import again`, which is safe to repeat. GitHub's rate limit, a timeout or a 5xx answer is an `unavailable` refusal (HTTP 502) with a plain text.
