# OIDC and tenants

Set `auth.oidc.issuer` and the server verifies bearer tokens. Without it every caller is the local principal and `serve` binds loopback only unless `--insecure`. A complete file is [`examples/oidc`](../../examples/oidc/config.yaml); keys are in the [configuration reference](../reference/config.md).

## Token checks

- `auth.oidc.issuer`: https, or http on a loopback host. `audience` is required to serve, and so is `server.public_url`, which names the protected resource (RFC 9728 metadata at `/.well-known/oauth-protected-resource`). With the `ui` role (a default role) `auth.oidc.client_id` and `ui.session_key` (at least 32 characters) are required too.
- Groups come from `auth.claims.groups` (a top-level claim, else a dotted path such as `realm_access.roles`). `groups_prefix` is stripped first, then `groups_map` renames (`eng-leads: skills-approvers`).

## Tenants

Tenants come only from groups, never from a token claim. Each `tenancy.tenants[]` entry has a `name` (lowercase letters, digits, `-`, `_`) and the `groups` it admits. A caller in groups of several tenants must pick one with the `X-Any-Skills-Tenant` header (the UI has a picker); a name the groups do not grant, or no grant at all, is refused. Without a `tenants` list every caller is in `tenancy.default_tenant`.

## Roles

Per tenant, `access` lists groups:

| Role | Allows |
|---|---|
| `readers` | read specs, documents and tasks |
| `writers` | create and change specs, documents, tasks and edges |
| `approvers` | approve or reject a spec in review |
| `admins` | every role |

A tenant without an `access` block uses the top-level `access`. `local.principal.groups: ["*"]` is for local mode only.

## Login

`any-skills login` signs a CLI in against `remote.url` with `auth.oidc.issuer` and `client_id`: browser with PKCE by default, `--device` for SSH. The token is cached per `remote.url` (mode 0600) and refreshed; `logout` removes it. In CI set `ANY_SKILLS_REMOTE__TOKEN`, which wins over the cache.

```sh ci
mkdir -p .any-skills
cat >.any-skills/config.yaml <<'YAML'
auth:
  oidc:
    issuer: https://id.example.com/realms/main
    audience: any-skills
tenancy:
  tenants:
    - name: platform
      groups: [platform-team]
      access:
        readers: [platform-team]
        writers: [platform-team]
        approvers: [platform-team]
YAML
any-skills config validate
```
