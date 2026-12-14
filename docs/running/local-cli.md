# Local CLI

One process per command, a SQLite file, no server and no auth: the local user holds every role of the default tenant. The database is `database.url` (env `ANY_SKILLS_DATABASE__URL`, flag `--database-url`), by default a file under `data_dir`. Config is read from `.any-skills/config.yaml` and `.any-skills/*.config.yaml` from `$HOME` down to the working directory, `$ANY_SKILLS_DIR`, then `--config` or `$ANY_SKILLS_CONFIG` (see the [config reference](../reference/config.md)).

```sh ci
export ANY_SKILLS_DATABASE__URL="file:$PWD/running-local.db"
any-skills config validate
any-skills migrate
any-skills spec create running-demo --title "Running demo"
any-skills spec list
any-skills whoami
```

Migrations also run when the store is opened; `migrate` applies them and exits. `-o json` prints machine-readable output. The longer walk-through is the [quickstart](../quickstart/local-cli.md); every command is in the [CLI reference](../reference/cli/any-skills.md).
