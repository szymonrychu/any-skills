## any-skills config

Inspect the effective configuration

### Options

```
  -h, --help   help for config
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
* [any-skills config schema](any-skills_config_schema.md)	 - Print the JSON Schema of the configuration
* [any-skills config show](any-skills_config_show.md)	 - Print the effective configuration with secrets redacted
* [any-skills config validate](any-skills_config_validate.md)	 - Load and validate the configuration (exit 78 when invalid)

