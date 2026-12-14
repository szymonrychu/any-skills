## any-sdd approve

Approve or reject a spec in review

```
any-sdd approve <spec> [flags]
```

### Options

```
  -h, --help             help for approve
      --note string      note recorded with the verdict
      --verdict string   approve or reject (required)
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

