## any-skills admin reindex

Re-link imported skills and list the ones edited before they became read-only

### Synopsis

Make the links between the skills imported from one repository match their text,
and list the imported skills whose draft or published version was edited here.
Admin only. Run it once after upgrading; a second run only re-links.

```
any-skills admin reindex [flags]
```

### Options

```
  -h, --help   help for reindex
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

* [any-skills admin](any-skills_admin.md)	 - Administer the local database (full backup export and import)

