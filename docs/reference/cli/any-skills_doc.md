## any-skills doc

Put, read and list the versioned documents of a spec

### Options

```
  -h, --help   help for doc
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
* [any-skills doc get](any-skills_doc_get.md)	 - Print a document body (the latest version unless --version is set)
* [any-skills doc put](any-skills_doc_put.md)	 - Store the next version of a document of any kind (plan, research, impl_plan, retro or a custom name); its headings rebuild the kind's card tree
* [any-skills doc versions](any-skills_doc_versions.md)	 - List the versions of a document, newest first

