## any-skills

Skills for AI agents: service, CLI and MCP server in a single binary

### Options

```
      --config string         path to a config file layered over the discovered ones (default: $ANY_SKILLS_CONFIG)
      --database-url string   database URL
  -h, --help                  help for any-skills
      --log-format string     log format: text or json
      --log-level string      log level: debug, info, warn, error
  -o, --output string         output format: text or json (default "text")
      --tenant string         local tenant (ANY_SKILLS_TENANT wins over this flag)
```

### SEE ALSO

* [any-skills admin](any-skills_admin.md)	 - Administer the local database (full backup export and import)
* [any-skills category](any-skills_category.md)	 - List, create, rename and delete categories
* [any-skills config](any-skills_config.md)	 - Inspect the effective configuration
* [any-skills login](any-skills_login.md)	 - Sign in to the remote instance and cache the token
* [any-skills logout](any-skills_logout.md)	 - Revoke and forget the cached token of the remote instance
* [any-skills mcp](any-skills_mcp.md)	 - Run the MCP server over stdio (proxies to the remote when remote.url is set)
* [any-skills migrate](any-skills_migrate.md)	 - Apply pending database migrations to the local database and exit
* [any-skills serve](any-skills_serve.md)	 - Run the HTTP service (API, MCP and web UI, per server.roles)
* [any-skills skill](any-skills_skill.md)	 - List, read, write, publish, export, delete and import skills
* [any-skills version](any-skills_version.md)	 - Print build information
* [any-skills whoami](any-skills_whoami.md)	 - Print the principal commands run as (subject, tenant, groups, admin) and its roles

