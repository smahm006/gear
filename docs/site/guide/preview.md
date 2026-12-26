# Previewing changes

Gear offers two checks to make before applying a playbook.

| Command | Contacts hosts | What it tells you |
| --- | --- | --- |
| `--syntax-check` | No | The files load: keys, tags, expressions, roles and literal notifications are valid |
| `--check` | Yes | What Gear can predict would change |
| Neither | Yes | Makes the changes |

The two flags cannot be combined. Syntax checking validates `output` even
on filtered tasks, roles and handlers. It leaves runtime variables unresolved
and never queries an SSH agent or evaluates a module.

A preview evaluates each eligible task and runs its read-only query. Gear
can open a connection even when the command itself will be skipped. Passive
operations run, including local controls that need no connection. A failed
query follows the [failure policy](./failure) without dispatching an operation.

```sh
gear -i inventory.yml -p playbook.yml --syntax-check
gear -i inventory.yml -p playbook.yml --check -vv
```

Use `-vv` with `--check`. Without it, most predictions are counted in the
summary but not listed.

## What runs in a preview

| Task | Under `--check` |
| --- | --- |
| `!shell` | Does not run. Shown as `would_execute` |
| `!facts` | Gathers facts, which only reads |
| `!set`, `!echo`, `!debug`, `!assert`, `!fail` | Run normally |

`gear_check_mode` is `true` during a preview, for wording messages or skipping
a task that makes no sense there. A task can still fail: a failed assertion
stops the host, just as it would when applying.

## Unavailable command output

A command that did not run has no `rc`, `out` or `err`, and a saved result says
`skipped: true`. This applies to read-only commands too: `report.changed: false`
does not make Gear run them. Anything that reads the output must allow for this.

**Runnable input.** Save these two files in a new, empty directory. It runs on
`localhost` and prints the system name.

`inventory.yml`

```yaml
local:
  hosts: localhost
```

`playbook.yml`

```yaml
- name: Preview safely
  groups: [local]
  post:
    - !shell
      name: Read the system name
      cmd: uname -s
      report:
        changed: false
      save: system
    - !echo
      name: Show it
      msg: "{{ if .system.skipped }}not measured{{ else }}{{ trim .system.out }}{{ end }}"
```

```sh
gear -i inventory.yml -p playbook.yml --check
gear -i inventory.yml -p playbook.yml
```

The preview prints `not measured`. Applying on Linux prints `Linux`.

## Notifications

A preview runs the handlers that would be notified, under the same rules: they
preview their commands and write nothing.

| Message | Meaning |
| --- | --- |
| `predicted notification` | Gear has seen a difference that would change |
| `potential notification` | A command that did not run might report a change |

A command that could lead to a notification, through its own `notify` or that of
a block around it, is counted as `potential` in the summary, not as `skipped`. A `report.changed` that is false without reading the output, such as
`false`, rules the notification out.

## Limits

A preview describes each task against the host as it is now.

- Nothing is created, so a later task does not see what an earlier one would
  have made.
- A predicted write can still fail, for example on permissions.
- Anything that depends on command output is unknown.
- A previewed command has no `attempts`, because it was never run.

Back to the [guide index](./).
