## any-sdd outline

Read and publish a document's card tree

### Options

```
  -h, --help   help for outline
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
* [any-sdd outline get](any-sdd_outline_get.md)	 - Print the card tree: indented ids and titles
* [any-sdd outline import](any-sdd_outline_import.md)	 - Build the card tree from markdown headings (--file, - for stdin) or from the latest document (--from-document)
* [any-sdd outline publish](any-sdd_outline_publish.md)	 - Compile the card tree into the next version of the document

