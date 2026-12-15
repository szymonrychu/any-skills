## any-skills skill scan

List the skills a GitHub repository holds at one version, and what an import would do

### Synopsis

Read a public GitHub repository at a tag, branch or commit and list its skills with
the status each would get: new, unchanged, update, edited, taken or blocked. Nothing
is stored. <repo> is owner/name, or the https://github.com/ address of the repository. The output names
the commit sha; give it to 'skill import' so a moved tag cannot change what is
imported.

```
any-skills skill scan <repo> [flags]
```

### Options

```
      --folder string    only skills below this folder of the repository
  -h, --help             help for scan
      --version string   tag, branch or commit (required)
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

