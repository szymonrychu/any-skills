## any-skills rag push

Push the specs changed since the last push to any-rag (once, for the local tenant)

### Synopsis

Render every spec touched since the stored cursor and upload it to rag.url (collection rag.collection, token rag.token). The cursor lives in the local database, so the command is refused when remote.url is set.

```
any-skills rag push [flags]
```

### Options

```
  -h, --help   help for push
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

* [any-skills rag](any-skills_rag.md)	 - Push specs and tasks to any-rag

