## any-sdd

Spec-driven development service, CLI and MCP server in a single binary

### Options

```
      --config string         path to a config file layered over the discovered ones (default: $ANY_SDD_CONFIG)
      --database-url string   database URL
  -h, --help                  help for any-sdd
      --log-format string     log format: text or json
      --log-level string      log level: debug, info, warn, error
  -o, --output string         output format: text or json (default "text")
      --tenant string         local tenant (ANY_SDD_TENANT wins over this flag)
```

### SEE ALSO

* [any-sdd admin](any-sdd_admin.md)	 - Administer the local database (full backup export and import)
* [any-sdd approvals](any-sdd_approvals.md)	 - List the approvals of a spec, newest first
* [any-sdd approve](any-sdd_approve.md)	 - Approve or reject a spec in review
* [any-sdd card](any-sdd_card.md)	 - Edit the cards of a document tree
* [any-sdd config](any-sdd_config.md)	 - Inspect the effective configuration
* [any-sdd doc](any-sdd_doc.md)	 - Put, read and list the versioned documents of a spec
* [any-sdd edge](any-sdd_edge.md)	 - Add or remove edges between specs and tasks
* [any-sdd graph](any-sdd_graph.md)	 - Show the task graph of a spec
* [any-sdd history](any-sdd_history.md)	 - List history events in ascending order
* [any-sdd login](any-sdd_login.md)	 - Sign in to the remote instance and cache the token
* [any-sdd logout](any-sdd_logout.md)	 - Forget the cached token of the remote instance
* [any-sdd mcp](any-sdd_mcp.md)	 - Run the MCP server over stdio (proxies to the remote when remote.url is set)
* [any-sdd migrate](any-sdd_migrate.md)	 - Apply pending database migrations to the local database and exit
* [any-sdd outline](any-sdd_outline.md)	 - Read and publish a document's card tree
* [any-sdd rag](any-sdd_rag.md)	 - Push specs and tasks to any-rag
* [any-sdd serve](any-sdd_serve.md)	 - Run the HTTP service (API, MCP and web UI, per server.roles)
* [any-sdd skills](any-sdd_skills.md)	 - Show or install the any-sdd agent skill
* [any-sdd spec](any-sdd_spec.md)	 - Create, list, show and update specs
* [any-sdd task](any-sdd_task.md)	 - Create, list, show and update tasks
* [any-sdd version](any-sdd_version.md)	 - Print build information
* [any-sdd whoami](any-sdd_whoami.md)	 - Print the principal commands run as (subject, tenant, groups, admin)

