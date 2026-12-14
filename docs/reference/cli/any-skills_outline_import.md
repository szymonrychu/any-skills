## any-skills outline import

Build the card tree from markdown headings (--file, - for stdin) or from the latest document (--from-document)

```
any-skills outline import <spec> <kind> [flags]
```

### Options

```
      --file string       markdown file, - for stdin
      --from-document     import the latest published version of this kind
  -h, --help              help for import
      --replace           replace a tree that already has cards
      --split-level int   deepest heading level that becomes a card (1 to 6, default 6)
      --title string      root card title when the markdown has no single top heading
      --topic string      research topic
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

* [any-skills outline](any-skills_outline.md)	 - Read and publish a document's card tree

