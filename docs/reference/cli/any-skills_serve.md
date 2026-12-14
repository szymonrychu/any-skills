## any-skills serve

Run the HTTP service (API, MCP and web UI, per server.roles)

### Synopsis

Serve the HTTP API, the MCP endpoint and the web UI, as selected by server.roles.

With auth.oidc.issuer set every request needs a bearer token from that issuer. Without it every client acts as the local principal, so a listen address that is not loopback is refused unless --insecure is given.

A local tenant (--tenant or ANY_SKILLS_TENANT) applies only without an issuer.

```
any-skills serve [flags]
```

### Options

```
  -h, --help            help for serve
      --insecure        allow a non-loopback listen address without authentication
      --listen string   listen address (overrides server.listen)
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

