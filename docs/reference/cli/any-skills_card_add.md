## any-skills card add

Add a card (the first card without --parent is the root)

```
any-skills card add <spec> <kind> [flags]
```

### Options

```
      --body string    card body (markdown)
      --file string    read the body from FILE, - for stdin
  -h, --help           help for add
      --parent int     parent card id (0 adds the root)
      --position int   0-based position among siblings (default: last)
      --title string   card title (required)
      --topic string   research topic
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

