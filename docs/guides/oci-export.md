# OCI export

A server with the API role can export the published skills as one OCI image per category in a registry, so a system that mounts skills from images can use them without reading the API. The export is off until `export.oci.registry` is set.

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

Every `interval` the server looks for the current published version of each skill, in every tenant, that has no image yet, or whose image is stale because the skill was renamed or moved to another category (the category it left is bundled again too). For each such category it builds one image of all the current published skills of that category and pushes it to `<registry>/<repository>/<tenant>/categories/<category>:d-<12 hex>`, where the tag is the first 12 hex digits of the image digest. The image has one gzip layer with a directory per skill: `<skill>/SKILL.md` and every supporting file at `<skill>/<path>`; the executable bit is kept. The same files always give the same image digest, so publishing again without a change moves nothing.

The digest reference, `<registry>/<repository>/<tenant>/categories/<category>@sha256:<hex>`, is stored on the current version of every skill in the bundle and shown as `artifact` on the skill summary and on the version in the JSON of the API (the CLI prints it with `-o json`). `artifact_path` is the skill's directory in the bundle, which is the skill name. A system that mounts a skill uses the digest reference as the image and `artifact_path` as the path in it. A skill whose current version is not exported yet has neither. Mount by the digest reference, never by the tag.

Publishing a skill gives its category a new bundle, so every skill of the category moves to the new `artifact`. One image serves many skills, so a consumer that counts volumes per image needs one for a whole category.

## Headers

The `SKILL.md` in the image has its header rewritten to the Agent Skills spec, because a consumer that reads headers strictly fails on any other key. It keeps `name`, `description` (cut to 1024 characters), `license`, `compatibility` (cut to 500), `allowed-tools` (a string or a list of strings) and `metadata`. Every other key is folded into `metadata` as text, a list comma-joined and a nested map flattened to dotted keys (`credits.author`); a key `metadata` already has wins. The stored skill and the body of `SKILL.md` are not changed.

A skill whose name is not a valid skill name, or whose header cannot be read, is left out of its bundle with a warning in the log, and the rest of the bundle is still pushed. It stays without an artifact, so each pass pushes the same bundle again.

## Limits and failures

An image holds at most 10000 entries (files and their folders) and 100 MiB of content. The limits apply to the whole bundle: a category over a limit is logged at each pass and stays without an image; publish a smaller one or move skills to another category.

A registry that is down, or refuses the login, is logged and nothing is recorded. The next pass tries again, so no version is lost. Only current versions are exported: a version replaced before its bundle was pushed is never exported.

The registry decides how long images are kept; old bundles are not removed by the server.
