## any-sdd mcp

Run the MCP server over stdio (proxies to the remote when remote.url is set)

### Synopsis

Serve the MCP tools over stdin and stdout for a local MCP client.

Stdout carries only MCP messages: logs go to stderr. With remote.url set every tool call is an API call to the remote, with the token from ANY_SDD_REMOTE__TOKEN; otherwise the tools use the local database and the local principal.

```
any-sdd mcp [flags]
```

### Options

```
  -h, --help   help for mcp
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

