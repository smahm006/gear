# Tasks

A task is one step. A YAML tag such as `!shell` chooses the
**module** that does the work. The other keys are the module's parameters and
a few modifiers that every task accepts.

**Fragment** of a task list:

```yaml
- !shell
  name: Check the configuration
  cmd: test -r app.conf
  report:
    changed: false
  with:
    condition: eq .app_environment "production"
    tags: [config]
```

`cmd` belongs to `!shell`. `name` labels the task in the output.
`with` controls whether and how it runs.

## Modules

| Tag | Purpose |
| --- | --- |
| [`!shell`](../modules/shell) | Run a command |
| [`!set`](../modules/set) | Assign variables |
| [`!facts`](../modules/facts) | Gather facts about the host |
| [`!echo`](../modules/echo) | Print a message |
| [`!debug`](../modules/debug) | Print variables |
| [`!fail`](../modules/fail) | Fail with a message |
| [`!assert`](../modules/assert) | Fail unless a condition holds |

`!block` is not a module. It groups tasks under shared settings.

## Modifiers

| Key | Effect |
| --- | --- |
| `name` | Label shown in the output |
| [`output`](../reference/modifiers#output) | Limit stdout or hide sensitive task data |
| `save` | Store the result in a variable for this host |
| `report` | Set `changed` or `failed` from a condition |
| `with.condition` | Run only when the expression is true |
| `with.items` | Repeat for each element, available as `.item` |
| `with.key` | Index a loop's saved results by a field of each item |
| `with.tags` | Labels for `--tags` |
| `with.sudo` | Run as another user, or `false` to run without sudo |
| `with.delegate_to` | Run on a different host |
| `with.subscribe` | On a handler, the notification it answers |
| `and.errors` | `fail` (default), `ignore` or `abort` |
| `and.retry` | Attempts to make after a failure |
| `and.delay` | Seconds between attempts, 1 by default |
| `and.notify` | Trigger handlers when the task changes something |

**Fragment** of a task list:

```yaml
- !shell
  name: Wait for the service
  cmd: curl -fsS http://localhost:{{ .item }}/health
  report:
    changed: false
  with:
    items: [8080, 8081]
  and:
    retry: 5
    delay: 2
```

## Blocks

A block applies `with` settings to several tasks.

**Fragment** of a task list:

```yaml
- !block
  name: Production settings
  with:
    condition: eq .app_environment "production"
    tags: [config]
  tasks:
    - !shell
      cmd: test -r app.conf
      report:
        changed: false
    - !shell
      cmd: test -r secrets.conf
      report:
        changed: false
```

Blocks can be nested. Retries go on the tasks inside, not on the block.

## Two kinds of tag

The **module tag**, `!shell`, says what a task does. **Selection tags**, in
`with.tags`, say when you want it to run.

```sh
gear -i inventory.yml -p playbook.yml --tags "config AND NOT slow"
```

With `--tags`, only matching tasks run, and untagged tasks are left out. A task
also carries the tags of the blocks around it and of its role. The expression
takes `AND`, `OR`, `NOT` and parentheses. A name that no task carries is an
error. Handlers need no tags. They still run when a selected task notifies them.

Selection does not follow dependencies. If a selected task reads a variable
saved by a task you left out, that variable is missing.

Next: [Roles](./role).
