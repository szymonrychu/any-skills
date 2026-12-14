## any-skills card move

Move a card with its branch under another parent

```
any-skills card move <spec> <id> [flags]
```

### Options

```
  -h, --help           help for move
      --parent int     new parent card id
      --position int   0-based position among siblings (default: last)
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

* [any-skills card](any-skills_card.md)	 - Edit the cards of a document tree

