# Roadmap

Owned by the maintainer. Agents do not edit it.

## Now

Agreed scope of the first release (spec S-17, owner requirements 1 to 8, decisions 93 and 96 to 100). Delivered in v0.1.0:

- MCP server with separate getting and editing tools (requirements 1, 4, 6). The connection to the agents platform is deployment work, not part of the release.
- Skills edited inside any-skills as markdown, with completion and references that follow renames (requirement 2, decision 93); no other import than markdown, bytes unchanged (decision 98).
- Categories and a graph of the skills that mention skills (requirement 3); delete refused while a skill is mentioned, naming every mention in the web UI and MCP (decision 96); a deleted skill keeps its cards, files and versions and an admin brings it back in the web UI or API.
- Web editing with cards (requirement 5) on SQLite and Postgres, tested first.
- Multi-tenant from the groups of the token (requirement 7).
- Import from GitHub at a pinned version over MCP, the web UI and the CLI; agents import only from `import.agent_repos` (the owner's new requirement).
- Agents change and publish skills (decision 97); changes view, restore, publish check and download (decision 100); agent names for reviewer, researcher, implementor and claude-code clients come from `auth.agent_clients` (decision 99).
- Where the plan corrections moved something, this file describes what was built: `skill_put` stays open to agents, `import.agent_repos` is the boundary for agent imports, and the prompt sentence is a second layer.

## Next

- Deployment: Keycloak client and groups, the chart release in the cluster, the agents platform binding and the MCP login proxy, each as its own reviewed change.
