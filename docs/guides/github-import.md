# Import from GitHub

Skills of a public GitHub repository can be imported at a tag, branch or commit: the web UI (Import), MCP (`repo_scan`, then `repo_import`) and the CLI.

```sh
any-skills skill scan example-org/skills --version v1.3.2
any-skills skill import example-org/skills --version v1.3.2 --sha <sha from the scan> --path engineering/tdd --path . --category imported --publish
```

## What a scan shows

`repo` is `owner/name`, or the `https://github.com/` address of the repository (with `.git` or a final slash allowed). A longer URL is refused: give the version and the folder in their own fields. The scan resolves the version to a full commit sha, reads the archive of that commit as a stream (nothing is run or written to disk) and lists every folder that holds a `SKILL.md`. A file belongs to the nearest skill above it. A skill at the root of the repository has the path `.`.

| Status | Meaning | Import |
|---|---|---|
| `new` | not here, name free | creates a draft |
| `taken` | not here, a skill with that name exists | refused unless you give another name |
| `unchanged` | here, same text as upstream | changes no text; the recorded version and sha move on |
| `update` | here, not changed here since the last import | replaces the draft |
| `edited` | here, changed here since the last import | replaces the draft; the local change is lost |
| `blocked` | cannot be imported: not UTF-8, broken header, no description, too large | never |

The name is the header's, else the folder's. The category is the folder above the skill (lower case), else the repository's name; missing categories are created. An update keeps the local name, trigger line and category. Skills that were imported from the repository and are missing at the new version stay unchanged and are listed in the problems.

## Routes and the pick

Over HTTP the two steps are `POST /api/v1/repos/scan` (`repo`, `version`, optional `folder`) and `POST /api/v1/repos/import` (`repo`, `version`, `sha`, `skills`, optional `category` (for new skills without their own) and `publish`). Over MCP they are `repo_scan` and `repo_import`. Each entry of `skills` is a pick: `path` (from the scan), and optionally `name` (another name when the skill's is taken) and `category`. `publish` is not part of a pick: it is set once for the whole import and publishes each skill after the publish check; a skill that fails the check stays a draft and its result says why. Each skill is imported or refused on its own, and the result names the reason.

## In the web UI

Writers and admins see `Import` in the navigation (readers do not, and get 403 on its routes). The form takes the repository, the version and an optional folder. The scan page then shows the commit sha, any problems that are not tied to one skill (for a version that is itself a commit sha: it is taken as given and may come from a fork), and every skill found, grouped by proposed category, with its status, its files (all of them, not the cut list of MCP), its problems and the lenient-header note. `new` and `update` are ticked; `edited` (its local change is lost) and `taken` (with a field for another name) are not; `unchanged` and `blocked` cannot be picked. Each pick has a category field (empty means the proposed category, or the skill's own for an update), and there is one category for all and a `publish` box. The sha of the scan is posted back with the picks, so a branch that moves between scan and import changes nothing. The result page lists every picked skill with its result, reason and a link. If GitHub is slow the page says `GitHub did not answer in time; try again` (HTTP 502) and keeps what you typed. Publishing follows the publish check; only an admin can publish a skill over it, from its changes page. The skill page shows the repository, path, version and short sha with a link to GitHub, `changed here` once a text that differs from the import has been published (an unpublished local edit shows as status `edited` on a scan, not on the page), and `Look for another version`, which opens the form with the repository and the skill's folder filled in.

## Syncing, read-only skills and links

A sync (importing a skill again) always replaces the draft with the upstream text and files; a local edit is lost, so there is no overwrite option. An imported skill is read-only: its text, files, name and category change only by importing again. Writers can still publish it, and only an admin can delete it. Skills imported from the same repository link to each other where the upstream text names them (`/name`, a `name` skill, `prefix:name`, a link to `name/SKILL.md`, and `[[skill:name]]`); the text is not changed and the links show in the graph and the mention lists, whatever order the skills were imported in.

Skills imported before they became read-only may hold local edits. `any-skills admin reindex` (local, admin only) re-links every imported skill, lists the imports whose draft or published version differs from the import, and keeps each such skill as an editable copy named `<name>-local`. The original stays imported and the next sync replaces its draft. Run it once after upgrading; a second run only re-links.

## Pinned versions

`repo_import` and `skill import` take the sha that the scan showed and never resolve the version again, so a tag that moved in between cannot bring other text. The exception is an agent: its import resolves the version again and is refused with a text to scan again if the version no longer names the scanned sha. A skill remembers repository, path, version and sha; the web UI links to `https://github.com/<repo>/tree/<sha>/<path>`.

## Limits and failures

At most 64 MiB compressed, 256 MiB unpacked, 50,000 entries, 500 skills, 512 files and 16 MiB per skill, 30 seconds of fetching; one fetch at a time per process. Only the two GitHub hosts are contacted, no token is sent. A file with an unsafe path, a symlink or a file over the limits is left out and named in the problems; the rest of the skill is imported. If GitHub does not answer in time the text is `GitHub did not answer in time; try again`; an import is safe to run again, finished skills are `unchanged`. A scan or import takes at most 50 seconds in all, fetch wait included; after 45 seconds no further skill is started and the rest say `not reached in time; run the import again`. Skills that were already finished stay imported and are returned. GitHub's rate limit, a timeout or a 5xx answer is an `unavailable` refusal (HTTP 502). A skill whose header is not strict YAML (for example an unquoted description with `: `) is kept byte for byte and read line by line, with a note, as Claude Code reads it.

## Who may import

People in the web UI and the owner's own login may import from any public repository. A caller that runs as an agent (a client in `auth.agent_clients`) may import only from the repositories in `import.agent_repos`; otherwise it is refused before anything is fetched, and the refusal tells it to ask the owner. Entries are lower case: `owner/name`, `owner/*` or `*`. An agent names a tag or branch, never a commit: an all-hex version of 4 to 40 digits (any case, so a branch or tag named like hex too) is refused with "agents name a tag or branch; a commit sha is for people", because GitHub serves the commits of forks under the parent's name. On import an agent's sha must equal what its version resolves to now, else the import is refused and says to scan again. People may give a sha; the scan says it is taken as given and may come from a fork.

```yaml
import:
  agent_repos:
    - example-org/skills
    - other-org/*
```

```sh ci
export ANY_SKILLS_DATABASE__URL="file:$PWD/import.db"
mkdir -p .any-skills
cat >.any-skills/config.yaml <<'YAML'
import:
  agent_repos:
    - example-org/skills
    - other-org/*
YAML
any-skills config validate
if any-skills skill scan example-org/skills 2>scan.err; then echo "a scan needs a version" >&2; exit 1; fi
grep -q -- '--version is required' scan.err
rm -rf .any-skills
```
