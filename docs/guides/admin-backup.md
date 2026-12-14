# Admin backup

`any-skills admin export` writes a full copy of a local database to a `.tar.gz`, and `admin import` restores it. The archive is portable: export from SQLite and import into Postgres, or the other way round. It holds every row of every tenant: specs, every document version, approvals, tasks, cards, comments, decisions, edges, history and the any-rag push cursor, with their ids. Only an admin can run the commands, and only against a local database (no HTTP endpoint, no remote).

The design follows any-rag's admin backup: one NDJSON file of raw rows per table in a tar.gz, a manifest first, portable timestamps.

## Who may run it

Local commands run as `local.principal`. A backup spans every tenant, so the principal needs the admin role in the top-level `access` block and in every tenant's own `access` block. The default principal (group `*`) holds every role. With a narrower principal, give it a group listed in `access.admins` (and in each tenant's `access.admins` where a tenant has its own block). Otherwise both commands fail with "forbidden" before the database is opened.

## Move SQLite to Postgres

```sh ci
mkdir -p backup && cd backup
cat >src.yaml <<'YAML'
database: {driver: sqlite, url: "file:./src.db"}
YAML
sed 's/src\.db/dst.db/' src.yaml >dst.yaml
any-skills --config src.yaml spec create alpha --title Alpha
any-skills --config src.yaml task create alpha --title "first task"
any-skills --config src.yaml admin export --out backup.tar.gz
any-skills --config dst.yaml admin import backup.tar.gz
any-skills --config dst.yaml task list
if any-skills --config dst.yaml admin import backup.tar.gz; then echo "expected a refusal" >&2; exit 1; fi
any-skills --config dst.yaml admin import backup.tar.gz --replace
```

For Postgres, point the destination config at it (`database: {driver: postgres}` with `ANY_SKILLS_DATABASE__URL` in the environment) and run the same `admin import`. Both commands print the row count of each table (`-o json` for machine output). The export is written to a temporary file next to `--out` and renamed when it succeeds, so a failed export never replaces an existing archive.

## Rules

- **Empty target.** Import refuses a database that holds any spec (exit 1, with a hint). `--replace` wipes every tenant's data, then restores, in one transaction.
- **One database per archive.** An archive restores one database. With SQLite and `--tenant` (or `ANY_SKILLS_TENANT`), the commands use that tenant's own file under `data_dir/tenants`; ids are per database, so two such files cannot be merged into one Postgres database. A server's shared SQLite database (no `--tenant`) holds every tenant and moves in one piece.
- **Quiesced server.** Stop `serve` (and any other writer) before exporting or importing. Export reads one snapshot, but import replaces the data under any server still running.
- **Same schema version.** Import accepts only an archive of the schema version of the running binary. For an older archive, restore it with the binary that wrote it, let that binary migrate, then export again.
- **Timestamps.** SQLite keeps milliseconds, Postgres microseconds: a Postgres to SQLite move truncates them, nothing else changes.
- **Spool space.** Export spools table data next to `--out` before writing the archive, so that directory needs room for the uncompressed data.

## Kubernetes

The image is distroless (no shell, no `tar`), so do not `kubectl exec` into the live pod. Scale the Deployment to 0, run `admin export` or `admin import` in a one-off pod from the same image and config (with the chart's PVC mounted at `/data` for SQLite, or the database URL Secret for Postgres), copy the archive out through a throwaway pod that has a shell, then scale back up. any-rag's [admin backup guide](https://github.com/szymonrychu/any-rag/blob/main/docs/guides/admin-backup.md#kubernetes) walks through the same pod manifests step by step.
