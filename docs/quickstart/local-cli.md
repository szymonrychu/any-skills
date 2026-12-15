# Quickstart: local CLI

One binary, one SQLite file, no server. Install `any-skills` (see the [README](../../README.md)); the database is created on first use at the URL below (default: under `data_dir`).

Create the database and ask who you are. The local user is admin of the default tenant, so it holds every role:

```sh ci
export ANY_SKILLS_DATABASE__URL="file:$PWD/local-cli.db"
any-skills migrate
any-skills whoami
any-skills -o json whoami | grep -q '"roles"'
any-skills --tenant acme whoami | grep -q 'tenant=acme'
```

Make a category, write a skill, publish it and read it back. A skill is a folder with a `SKILL.md` (and any supporting files); `put` creates it or replaces its text, and publishes the first version:

```sh ci
any-skills category create git
mkdir commit-messages
printf -- '---\nname: commit-messages\ndescription: Write commit messages in the house style\n---\n# Commit messages\n\nUse the imperative mood. See [[skill:branch-naming]] for branches.\n' >commit-messages/SKILL.md
any-skills skill put branch-naming - --category git <<'MD'
---
name: branch-naming
description: Name branches
---
# Branch naming

Use `topic/short-name`.
MD
any-skills skill put commit-messages ./commit-messages --category git | grep -q 'published commit-messages version 1'
any-skills skill list | grep -q 'commit-messages	git	v1'
any-skills skill get commit-messages | grep -q 'See `branch-naming` for branches'
any-skills skill export commit-messages ./exported
diff <(any-skills skill get commit-messages) exported/SKILL.md
```

The reference `[[skill:branch-naming]]` is written in the draft form; readers and exports get the current name in backticks. Replacing an existing skill needs `--draft-rev` (the refusal prints the current one), so a put never overwrites changes it has not seen. `skill export` writes into a folder that must not exist, or into one that does with `--overwrite`. `skill delete` keeps the skill's cards, files and versions; an admin can bring it back in the web UI.

```sh ci
if any-skills skill delete branch-naming 2>delete.err; then echo "a mentioned skill was deleted" >&2; exit 1; fi
grep -q 'branch-naming cannot be deleted: it is mentioned by commit-messages' delete.err
any-skills skill versions commit-messages | grep -q '^v1'
```

`-o json` prints machine-readable output for any command; every flag is in the [CLI reference](../reference/cli/any-skills.md).

Next: [MCP over stdio](mcp-stdio.md), [concepts](../concepts.md).
