## any-sdd config

Inspect the effective configuration

### Options

```
  -h, --help   help for config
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
* [any-sdd config schema](any-sdd_config_schema.md)	 - Print the JSON Schema of the configuration
* [any-sdd config show](any-sdd_config_show.md)	 - Print the effective configuration with secrets redacted
* [any-sdd config validate](any-sdd_config_validate.md)	 - Load and validate the configuration (exit 78 when invalid)

