## any-skills admin import

Restore a full backup into the local database

### Synopsis

Restore an archive written by admin export, from SQLite or Postgres into either.
The database must hold no spec unless --replace is given, which wipes every
tenant's data first. The archive must carry the schema version of this binary:
restore an older archive with the binary that wrote it, then export again.
Admin only. Stop the server first.

```
any-skills admin import <backup.tar.gz> [--replace] [flags]
```

### Options

```
  -h, --help      help for import
      --replace   wipe the database (every tenant) before restoring
```

### Options inherited from parent commands

```
      --config string         path to a config file layered over the discovered ones (default: $ANY_SKILLS_CONFIG)
      --database-url string   database URL
      --log-format string     log format: text or json
      --log-level string      log level: debug, info, warn, error
  -o, --output string         output format: text or json (default "text")
      --tenant string         local tenant (ANY_SKILLS_TENANT wins over this flag)
```

### SEE ALSO

* [any-skills admin](any-skills_admin.md)	 - Administer the local database (full backup export and import)

