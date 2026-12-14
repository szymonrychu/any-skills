# Quickstart: local CLI

One binary, one SQLite file, no server. Install `any-skills` (see the [README](../../README.md)); the database is created on first use at the URL below (default: under `data_dir`).

Create a spec, write its plan as a tree of cards, publish it, send the spec to review and approve it. The local user is admin of the default tenant, so it may approve:

```sh ci
export ANY_SKILLS_DATABASE__URL="file:$PWD/local-cli.db"
cat > plan.json <<'EOF'
[{"title": "Release notes page", "body": "A page listing release notes.", "children": [
  {"title": "Why", "body": "Users ask where changes are announced."},
  {"title": "Scope", "body": "One static page, newest release first."}]}]
EOF
any-skills spec create notes-page --title "Release notes page" --label docs
any-skills card tree notes-page plan --file plan.json
any-skills outline get notes-page plan
any-skills outline publish notes-page plan --note "first draft"
any-skills spec update notes-page --status review
any-skills approve notes-page --verdict approve --note "scope is clear"
any-skills spec get notes-page
```

Every card is one thought; `card add`, `card split`, `card join` and `card move` refine the tree, and moving the spec to review also publishes any tree whose compiled document changed. Cut the approved spec into tasks: `T-1` is the deliverable, `T-2` is part of it, `T-3` is a blocker outside the team that `T-1` depends on:

```sh ci
export ANY_SKILLS_DATABASE__URL="file:$PWD/local-cli.db"
any-skills task create notes-page --title "Build the page"
any-skills task create notes-page --title "Write the template" --part-of T-1
any-skills task create notes-page --title "Legal sign-off" --kind blocker
any-skills edge add T-1 depends_on T-3
any-skills task update T-2 --status in_progress
any-skills graph notes-page
any-skills graph notes-page --mermaid
any-skills history --spec notes-page --limit 5
```

`graph` shows each task with its status, `(blocked)` while a dependency is open, and its progress. The first task to start moves the spec to `in_progress`. `-o json` prints machine-readable output for any command; every flag is in the [CLI reference](../reference/cli/any-skills.md).

Next: [MCP over stdio](mcp-stdio.md), [concepts](../concepts.md).
