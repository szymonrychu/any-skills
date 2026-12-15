## any-skills skill import

Import skills from a GitHub repository at a pinned version as drafts

### Synopsis

Import the picked skills of a public GitHub repository. Run 'skill scan' first and
pass its sha with --sha, so exactly the scanned commit is imported. Each --path is
the path of one skill in the repository ("." for a skill at the root). A skill that
was changed here since the last import is refused unless --overwrite is given for
all picks. --publish publishes after the normal publish check.

```
any-skills skill import <repo> [flags]
```

### Options

```
      --category string    category for new skills that have none of their own
  -h, --help               help for import
      --overwrite          replace skills that were changed here since the last import
      --path stringArray   path of a skill in the repository; repeat for several
      --publish            publish the imported skills
      --sha string         commit sha from 'skill scan' (required)
      --version string     tag, branch or commit that was scanned (required)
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

