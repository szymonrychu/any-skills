## any-skills skill restore

Load an older version into the draft (publish it to make it current)

```
any-skills skill restore <name> --version N [flags]
```

### Options

```
      --draft-rev int   revision of the draft (default: the current one)
  -h, --help            help for restore
      --version int     the version to load (required)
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

* [any-skills skill](any-skills_skill.md)	 - List, read, write, publish, export, delete and import skills

