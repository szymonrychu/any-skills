# Publish check

A skill is read by agents, so what is published must not carry secrets or text a reader cannot see. Publishing (and `skill put`, and an import with publish) scans SKILL.md, every supporting file that is UTF-8 text, the description and the trigger line.

| Kind | What it finds |
|---|---|
| private key | a PEM private key header |
| AWS, GitHub, GitLab, Slack, Anthropic, OpenAI, Google, npm key or token, age key | the known formats of those secrets |
| JWT | three base64 parts starting with `eyJ` |
| password in URL | `scheme://user:password@host` |
| secret value | a word such as password, secret, token or api key (also inside names like `client_secret`) followed by `=` or `:` and a long random-looking value |
| hidden character | zero-width, bidirectional and tag characters, control characters; a leading byte order mark, a joiner between emoji and variation selectors are fine |

A refusal names the file, the line and the kind, never the text:

```text
not published: SKILL.md line 14: GitHub token; scripts/run.sh line 3: hidden character U+200B. Remove it, or ask an admin to publish it in the web UI
```

The draft is kept; fix the text and publish again. An admin can publish over the check in the web UI (a checkbox after the refusal), in the HTTP API (`override`) and with `any-skills skill publish --override`. The version and its history event then record `override: true`. MCP has no such argument.

```sh ci
export ANY_SKILLS_DATABASE__URL="file:$PWD/check.db"
any-skills category create ops
mkdir tidy
printf -- '---\nname: tidy\ndescription: Tidy a folder\n---\n# Tidy\n\nHidden here:\xe2\x80\x8b done.\n' >tidy/SKILL.md
if any-skills skill put tidy ./tidy --category ops 2>check.err; then echo "the check did not refuse" >&2; exit 1; fi
grep -q 'SKILL.md line 7: hidden character U+200B' check.err
printf -- '---\nname: tidy\ndescription: Tidy a folder\n---\n# Tidy\n\nNothing hidden here.\n' >tidy/SKILL.md
any-skills skill put tidy ./tidy --category ops | grep -q 'published tidy version 1'
```
