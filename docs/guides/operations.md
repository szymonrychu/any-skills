# Operations

## Migrations

Migrations are forward-only goose files for SQLite and Postgres. `any-skills serve` applies pending ones at start; `any-skills migrate` applies them to the configured database and exits (`-o json` prints driver and version).

With several replicas on Postgres, run `migrate` once before the servers start so they do not race. The chart does this in an initContainer (`migrate.enabled`, default true, Postgres only); SQLite has one replica and migrates on open.

```sh ci
ANY_SKILLS_DATABASE__URL="file:$PWD/ops.db" any-skills migrate -o json
```

## Backups

All state is the database. Back it up with the tools of its engine: `pg_dump` (or your platform snapshots) for Postgres, a copy of the SQLite file taken while the server is stopped, or `sqlite3 <file> ".backup <copy>"`. The any-rag push cursor is a table of the same database, so a restore resumes where it left off. To move between SQLite and Postgres, or to keep an engine-neutral copy, use [admin export and import](admin-backup.md). Back up the OIDC and UI secrets with your secret manager; any-skills holds no other secrets.

## Upgrades

Migrations only move forward and there is no downgrade. Take a backup, then roll the new image or chart version (they share the release number); the old binary may not run on a migrated database. Keep `ui.session_key` unchanged so browser sessions survive, and see [Kubernetes](../running/kubernetes.md) and [service](../running/service.md).

## Health

`/healthz` is liveness and `/readyz` readiness (database reachable); `log.format: json` suits log shippers.
