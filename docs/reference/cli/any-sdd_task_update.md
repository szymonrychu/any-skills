## any-sdd task update

Change a task's title, body, assignee or status

```
any-sdd task update <T-n> [flags]
```

### Options

```
      --assignee string    new assignee
      --body-file string   file with the new body (- for stdin)
  -h, --help               help for update
      --status string      move the task to this status
      --title string       new title
```

### Options inherited from parent commands

```
      --config string         path to a config file layered over the discovered ones (default: $ANY_SDD_CONFIG)
      --database-url string   database URL
      --log-format string     log format: text or json
      --log-level string      log level: debug, info, warn, error
  -o, --output string         output format: text or json (default "text")
      --tenant string         local tenant (ANY_SDD_TENANT wins over this flag)
```

### SEE ALSO

* [any-sdd task](any-sdd_task.md)	 - Create, list, show and update tasks

