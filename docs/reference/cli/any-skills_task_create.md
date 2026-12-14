## any-skills task create

Create a task or blocker in a spec

```
any-skills task create <spec> [flags]
```

### Options

```
      --assignee string    assignee
      --body-file string   file with the task body (- for stdin)
  -h, --help               help for create
      --kind string        task or blocker (default task)
      --part-of string     parent task, T-n
      --title string       task title (required)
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

* [any-skills task](any-skills_task.md)	 - Create, list, show and update tasks

