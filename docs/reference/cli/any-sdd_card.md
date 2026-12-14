## any-sdd card

Edit the cards of a document tree

### Options

```
  -h, --help   help for card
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

* [any-sdd](any-sdd.md)	 - Spec-driven development service, CLI and MCP server in a single binary
* [any-sdd card add](any-sdd_card_add.md)	 - Add a card (the first card without --parent is the root)
* [any-sdd card delete](any-sdd_card_delete.md)	 - Delete a card and its branch
* [any-sdd card join](any-sdd_card_join.md)	 - Merge a card into its previous sibling
* [any-sdd card move](any-sdd_card_move.md)	 - Move a card with its branch under another parent
* [any-sdd card split](any-sdd_card_split.md)	 - Cut a card body at a rune (character) offset; the tail becomes the next sibling
* [any-sdd card tree](any-sdd_card_tree.md)	 - Add a nested subtree from a JSON file of {title, body, children} nodes
* [any-sdd card update](any-sdd_card_update.md)	 - Change the title or body of a card

