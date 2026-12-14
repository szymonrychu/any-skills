## any-sdd history

List history events in ascending order

```
any-sdd history [flags]
```

### Options

```
      --after int     only events after this seq
  -h, --help          help for history
      --limit int     maximum events (default 100, max 1000)
      --spec string   only events of this spec
      --task string   only events of this task, T-n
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

