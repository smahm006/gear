# Shell

## Overview

`!shell` runs a command with `sh` on the host. Use it for work that no other
module does.

## Parameters

| Name | Type | Required | Default | Constraints |
| --- | --- | --- | --- | --- |
| `cmd` | String, templated | Yes | None | Not empty |

## Behaviour

Gear runs the command every time the task is reached. It cannot know what the
command does, so **idempotency is up to you**:

- make the command safe to repeat, or skip it with `with.condition`
- set `report.changed: false` on a command that only reads

Exit status 0 is a success and counts as `changed`. Any other status fails the
task, and `and.errors` and `and.retry` apply. A pipeline has the status of its
last command.

The command is interpreted by `sh`, not Bash. It gets no input, sees the
host's [`env`](../guide/inventory#environment) and runs under
[sudo](../guide/execution#sudo) when that applies. Relative paths resolve
against
[your current directory or the login user's home](../guide/playbook#where-paths-resolve).

A connection that fails or is cancelled is not an ordinary command failure.
See [Failures](../guide/failure#errors-that-cannot-be-ignored).

## Return values

The common fields are described in the
[result envelope](./#the-result-envelope). `!shell` adds these.

| Field | Type | Meaning |
| --- | --- | --- |
| `rc` | Number | Exit status |
| `out` | String | Retained stdout, including any captured final newline |
| `err` | String | Standard error |

| Result | `changed` | `failed` | `rc`, `out`, `err` | `changes` |
| --- | --- | --- | --- | --- |
| Exit status 0 | `true` | `false` | Yes | No |
| Other exit status | `false` | `true` | Yes | No |
| Skipped by a condition | `false` | `false` | No | No |
| Preview | `false` | `false` | No | The rendered command |

Gear keeps the first 64 KiB of each stream by default. Set
[`output.capture`](../reference/modifiers#output) to change stdout retention.
A shorter prefix can affect `report`. Truncation alone never fails or repeats
the command. The terminal shows dropped byte counts separately from the data.
A deliberate `none` discards stdout without a warning.

## Check mode

`--check` never runs the command, even one that only reads. The result has
`skipped: true`, `skip_reason: check_mode`, `check_mode: true` and `changes`,
a list holding the rendered command. There is no `attempts`.

A later task that reads `rc`, `out` or `err` must
[test `skipped` first](../guide/condition#skipped-results). A command that
could notify a handler is reported as a
[potential notification](../guide/preview#notifications).

## Examples

**Runnable input.** Save these two files in a new, empty directory. It runs on
`localhost` and creates one directory there.

`inventory.yml`

```yaml
local:
  hosts: localhost
```

`playbook.yml`

```yaml
- name: Prepare a directory
  groups: [local]
  post:
    - !shell
      name: Create it once
      cmd: test -d data && echo present || { mkdir data && echo created; }
      report:
        changed: contains .out "created"
      save: data
    - !echo
      name: Report
      msg: "{{ if .data.skipped }}not run{{ else }}{{ trim .data.out }}{{ end }}"
```

```sh
gear -i inventory.yml -p playbook.yml
```

The first run prints `created` and counts a change. The second prints `present`
and counts none. With `--check` it prints `not run`.

## Notes

- Templates insert values **without quoting**. Read
  [Shell commands and secrets](../guide/template#shell-commands-and-secrets)
  before templating a command.
- `output.sensitive: true` hides command text and stdout, including the
  preview. The saved value remains usable. Keep secrets out of stderr.
- A command that waits for input or never ends is not timed out.
