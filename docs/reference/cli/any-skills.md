## any-skills

Spec-driven development service, CLI and MCP server in a single binary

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
* [any-skills approvals](any-skills_approvals.md)	 - List the approvals of a spec, newest first
* [any-skills approve](any-skills_approve.md)	 - Approve or reject a spec in review
* [any-skills card](any-skills_card.md)	 - Edit the cards of a document tree
* [any-skills config](any-skills_config.md)	 - Inspect the effective configuration
* [any-skills doc](any-skills_doc.md)	 - Put, read and list the versioned documents of a spec
* [any-skills edge](any-skills_edge.md)	 - Add or remove edges between specs and tasks
* [any-skills graph](any-skills_graph.md)	 - Show the task graph of a spec
* [any-skills history](any-skills_history.md)	 - List history events in ascending order
* [any-skills login](any-skills_login.md)	 - Sign in to the remote instance and cache the token
* [any-skills logout](any-skills_logout.md)	 - Forget the cached token of the remote instance
* [any-skills mcp](any-skills_mcp.md)	 - Run the MCP server over stdio (proxies to the remote when remote.url is set)
* [any-skills migrate](any-skills_migrate.md)	 - Apply pending database migrations to the local database and exit
* [any-skills outline](any-skills_outline.md)	 - Read and publish a document's card tree
* [any-skills rag](any-skills_rag.md)	 - Push specs and tasks to any-rag
* [any-skills serve](any-skills_serve.md)	 - Run the HTTP service (API, MCP and web UI, per server.roles)
* [any-skills skills](any-skills_skills.md)	 - Show or install the any-skills agent skill
* [any-skills spec](any-skills_spec.md)	 - Create, list, show and update specs
* [any-skills task](any-skills_task.md)	 - Create, list, show and update tasks
* [any-skills version](any-skills_version.md)	 - Print build information
* [any-skills whoami](any-skills_whoami.md)	 - Print the principal commands run as (subject, tenant, groups, admin)

