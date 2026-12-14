## any-sdd task list

List tasks

```
any-sdd task list [flags]
```

### Options

```
      --assignee string   only tasks of this assignee
      --blocked           only blocked tasks (--blocked=false for unblocked)
  -h, --help              help for list
      --spec string       only tasks of this spec
      --status string     only tasks in this status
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

