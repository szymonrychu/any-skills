## any-skills admin export

Write a full backup of the local database (every tenant, every table) to a .tar.gz

### Synopsis

Write a full copy of the local database: specs, document versions, approvals,
tasks, cards, comments, decisions, edges, history and the RAG cursor of every tenant, ids kept. The archive
is portable: import it into SQLite or Postgres. Admin only. Stop the server
first; the archive is spooled in the directory of --out, so that needs room for
the uncompressed data. The file appears only when the export succeeded.

```
any-skills admin export --out <backup.tar.gz> [flags]
```

### Options

```
  -h, --help         help for export
      --out string   archive file to write (required)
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

