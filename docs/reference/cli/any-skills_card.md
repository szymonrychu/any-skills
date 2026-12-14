## any-skills card

Edit the cards of a document tree

### Options

```
  -h, --help   help for card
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

* [any-skills](any-skills.md)	 - Spec-driven development service, CLI and MCP server in a single binary
* [any-skills card add](any-skills_card_add.md)	 - Add a card (the first card without --parent is the root)
* [any-skills card delete](any-skills_card_delete.md)	 - Delete a card and its branch
* [any-skills card join](any-skills_card_join.md)	 - Merge a card into its previous sibling
* [any-skills card move](any-skills_card_move.md)	 - Move a card with its branch under another parent
* [any-skills card split](any-skills_card_split.md)	 - Cut a card body at a rune (character) offset; the tail becomes the next sibling
* [any-skills card tree](any-skills_card_tree.md)	 - Add a nested subtree from a JSON file of {title, body, children} nodes
* [any-skills card update](any-skills_card_update.md)	 - Change the title or body of a card

