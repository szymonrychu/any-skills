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

`-o json` prints machine-readable output for any command; every flag is in the [CLI reference](../reference/cli/any-skills.md).

Next: [MCP over stdio](mcp-stdio.md), [concepts](../concepts.md).
