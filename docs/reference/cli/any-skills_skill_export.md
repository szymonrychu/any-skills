## any-skills skill export

Write SKILL.md and the files of a published version into a new folder

### Synopsis

Write the published SKILL.md and every supporting file of a skill into a folder
that does not exist yet. Files are written only inside that folder: a path that
could leave it, a name that two files share on a case-insensitive disk, and a
symlink in the way are refused before anything is written. With --overwrite the
folder may exist and files of the same name are replaced; other files stay.

```
any-skills skill export <name> <folder> [flags]
```

### Options

```
  -h, --help          help for export
      --overwrite     write into an existing folder and replace files of the same name
      --version int   a published version (default: the current one)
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

