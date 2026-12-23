# Modules

A module does the work of a task. You choose it with a YAML tag, such as
`!shell`.

## Available modules

| Tag | Purpose |
| --- | --- |
| `!shell` | Run a shell command |
| `!set` | Assign variables while the playbook runs |
| `!facts` | Gather information about a host |
| `!echo` | Display a message |
| `!debug` | Inspect variables or a rendered message |
| `!fail` | Fail a task on purpose |
| `!assert` | Check that conditions hold |
