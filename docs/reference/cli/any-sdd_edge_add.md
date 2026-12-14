## any-sdd edge add

Add an edge (part_of between tasks, depends_on between any nodes)

```
any-sdd edge add <from> <relation> <to> [flags]
```

### Options

```
  -h, --help   help for add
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

* [any-sdd edge](any-sdd_edge.md)	 - Add or remove edges between specs and tasks

