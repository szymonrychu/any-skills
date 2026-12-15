## any-skills skill put

Create a skill or replace its text from a file, a skill folder or stdin, and publish it

### Synopsis

Create the skill, or replace the draft of an existing one, and publish it as one
new version. The source is a SKILL.md file, "-" for stdin, or a folder that holds
SKILL.md and the supporting files of the skill (files not in the folder stay).

A new skill needs a category; its description comes from --description or from
the header of the file. An existing skill needs --draft-rev, the revision of its
draft as shown by 'skill list --drafts -o json' or in the refusal of this
command, so a put never overwrites changes it has not seen.

```
any-skills skill put <name> <SKILL.md | folder | -> [flags]
```

### Options

```
      --category string      category (required for a new skill)
      --description string   description (default: the one in the file's header)
      --draft-rev int        revision of the existing draft to replace
  -h, --help                 help for put
      --note string          note of the new version
      --trigger string       trigger line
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

* [any-skills skill](any-skills_skill.md)	 - List, read, write, publish, export, delete and import skills

