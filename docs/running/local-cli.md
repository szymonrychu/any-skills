# Local CLI

One process per command, a SQLite file, no server and no auth: the local user holds every role of the default tenant. The database is `database.url` (env `ANY_SDD_DATABASE__URL`, flag `--database-url`), by default a file under `data_dir`. Config is read from `.any-sdd/config.yaml` and `.any-sdd/*.config.yaml` from `$HOME` down to the working directory, `$ANY_SDD_DIR`, then `--config` or `$ANY_SDD_CONFIG` (see the [config reference](../reference/config.md)).

```sh ci
export ANY_SDD_DATABASE__URL="file:$PWD/running-local.db"
any-sdd config validate
any-sdd migrate
any-sdd spec create running-demo --title "Running demo"
any-sdd spec list
any-sdd whoami
```

Migrations also run when the store is opened; `migrate` applies them and exits. `-o json` prints machine-readable output. The longer walk-through is the [quickstart](../quickstart/local-cli.md); every command is in the [CLI reference](../reference/cli/any-sdd.md).
