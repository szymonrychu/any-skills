## any-skills skill delete

Delete a skill; its cards, files and versions are kept

### Synopsis

Delete a skill. Nothing is lost: its cards, files and versions are kept, and an
admin can bring it back in the web UI. A skill that other skills mention cannot
be deleted until the mentions are gone.

```
any-skills skill delete <name> [flags]
```

### Options

```
  -h, --help      help for delete
      --rev int   revision of the skill (default: the current one)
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

