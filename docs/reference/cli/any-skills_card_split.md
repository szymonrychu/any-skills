## any-skills card split

Cut a card body at a rune (character) offset; the tail becomes the next sibling

```
any-skills card split <spec> <id> [flags]
```

### Options

```
      --at int         rune (character) offset in the body to cut at
  -h, --help           help for split
      --title string   title of the new card (required)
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

