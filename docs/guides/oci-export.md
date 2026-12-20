# OCI export

A server with the API role can export every published version as a one-layer OCI image in a registry, so a system that mounts skills from images can use them without reading the API. The export is off until `export.oci.registry` is set.

```sh ci
export ANY_SKILLS_DATABASE__URL="file:$PWD/oci.db"
mkdir -p .any-skills
cat >.any-skills/config.yaml <<'YAML'
export:
  oci:
    registry: registry.example.com
    repository: skills
    username_env: SKILLS_REGISTRY_USER
    password_env: SKILLS_REGISTRY_PASSWORD
    interval: 30s
YAML
any-skills config validate
rm -rf .any-skills
```

`registry` and `repository` are required together. `username_env` and `password_env` name the environment variables that hold the registry login; leave both empty for a registry that needs none. `interval` defaults to 30 seconds and is at least one second.

## What is exported

Every `interval` the server looks for the current published version of each skill, in every tenant, that has no image yet. For each one it builds an image and pushes it to `<registry>/<repository>/<tenant>/<skill>:v<version>`. The image has one gzip layer with `SKILL.md` at its root and every supporting file at its path; the executable bit is kept. The same files always give the same image digest.

The digest reference, `<registry>/<repository>/<tenant>/<skill>@sha256:<hex>`, is stored on the version and shown as `artifact` on the skill summary and on the version in the JSON of the API (the CLI prints it with `-o json`). A skill whose current version is not exported yet has no `artifact`. Mount by the digest reference, never by the tag.

## Limits and failures

An image holds at most 10000 entries (files and their folders) and 100 MiB of content. A version over a limit is logged at each pass and stays without an image; publish a smaller one.

A registry that is down, or refuses the login, is logged and nothing is recorded. The next pass tries again, so no version is lost. Only the current version is exported: a version replaced before its image was pushed is never exported.

The registry decides how long images are kept; the images of old versions are not removed by the server.
