## any-sdd admin

Administer the local database (full backup export and import)

### Synopsis

Commands for the operator of a local database. They open the database directly,
never a remote, and need a local principal with the admin role in every tenant.

### Options

```
  -h, --help   help for admin
```

### Options inherited from parent commands

```
      --config string         path to a config file layered over the discovered ones (default: $ANY_SDD_CONFIG)
      --database-url string   database URL
      --log-format string     log format: text or json
      --log-level string      log level: debug, info, warn, error
  -o, --output string         output format: text or json (default "text")
      --tenant string         local tenant (ANY_SDD_TENANT wins over this flag)
```

### SEE ALSO

* [any-sdd](any-sdd.md)	 - Spec-driven development service, CLI and MCP server in a single binary
* [any-sdd admin export](any-sdd_admin_export.md)	 - Write a full backup of the local database (every tenant, every table) to a .tar.gz
* [any-sdd admin import](any-sdd_admin_import.md)	 - Restore a full backup into the local database

