## any-sdd outline publish

Compile the card tree into the next version of the document

```
any-sdd outline publish <spec> <kind> [flags]
```

### Options

```
  -h, --help                    help for publish
      --impl-plan-file string   impl_plan header JSON file (default: the latest version's header)
      --note string             note describing the change
      --topic string            research topic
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

* [any-sdd outline](any-sdd_outline.md)	 - Read and publish a document's card tree

