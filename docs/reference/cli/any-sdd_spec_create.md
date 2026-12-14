## any-sdd spec create

Create a spec in draft

```
any-sdd spec create <name> [flags]
```

### Options

```
  -h, --help                help for create
      --label stringArray   label; repeat for several
      --title string        spec title (required)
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

* [any-sdd spec](any-sdd_spec.md)	 - Create, list, show and update specs

