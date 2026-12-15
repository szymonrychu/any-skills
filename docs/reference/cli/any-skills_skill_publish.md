## any-skills skill publish

Publish the draft of a skill as the next version

### Synopsis

Publish the draft as the next version. Without --draft-rev the draft as it is now
is published. --override publishes over a failed publish check and needs the
admin role.

```
any-skills skill publish <name> [flags]
```

### Options

```
      --draft-rev int   revision of the draft to publish (default: the current one)
  -h, --help            help for publish
      --note string     note of the new version
      --override        publish over a failed publish check (admin only)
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

