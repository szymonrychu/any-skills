## any-skills spec update

Change a spec's title, labels or status

```
any-skills spec update <spec> [flags]
```

### Options

```
  -h, --help                help for update
      --label stringArray   replace the labels; repeat for several
      --status string       move the spec to this status
      --title string        new title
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

* [any-skills spec](any-skills_spec.md)	 - Create, list, show and update specs

