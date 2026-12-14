## any-skills doc put

Store the next version of a document of any kind (plan, research, impl_plan, retro or a custom name); its headings rebuild the kind's card tree

```
any-skills doc put <spec> <kind> [flags]
```

### Options

```
      --file string     document body file, - for stdin (required)
      --header string   impl_plan header JSON file
  -h, --help            help for put
      --note string     note describing the change
      --topic string    research topic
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

* [any-skills doc](any-skills_doc.md)	 - Put, read and list the versioned documents of a spec

