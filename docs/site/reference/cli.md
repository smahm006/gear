# Command line

```text
gear [options] --inventory PATH --playbook PATH
```

Run `gear --help` for the options of your installed version. Running `gear`
with no arguments, or `gear help`, prints the same text. `gear --version` and
`gear version` print the version, build and date.

## Options

| Option | Value | Default | Effect |
| --- | --- | --- | --- |
| `-i`, `--inventory` | Path | Required | Inventory file |
| `-p`, `--playbook` | Path | Required | Playbook file |
| `-l`, `--limit` | [Expression](#selectors) | All hosts of each play | Limit hosts |
| `-t`, `--tags` | [Expression](#selectors) | All tasks | Limit tasks |
| `--check` | Switch | Off | [Preview](../guide/preview) without changing anything |
| `--syntax-check` | Switch | Off | Validate offline, then exit |
| `--extra-vars` | `name=value`, repeatable | None | Set a [variable](./variables). The last value of a name wins |
| `--roles` | Directory, repeatable | See [role search](./schema#role-search-path) | Where to find roles |
| `--forks` | Integer | `20` | Task attempts run at once. Values below 1 act as 1 |
| `--execution-order` | `task` or `host` | `task` | [Order of work](../guide/execution) |
| `--sudo` | User name | No sudo | Run tasks as this user |
| `-u`, `--user` | User name | Current user | SSH user |
| `--ssh-key` | Path | None | SSH private key |
| `--ssh-agent-socket` | Path | `SSH_AUTH_SOCK` | ssh-agent socket |
| `--known-hosts` | Path | `~/.ssh/known_hosts` | Host key file |
| `--ssh-port` | Port | `22` | SSH port |
| `--insecure-host-keys` | Switch | Off | Skip host key verification |
| `--log` | Path | No log | [Write events](#log-file) as JSON lines |
| `-v`, `-vv`, `-vvv` | Switch | Off | [More output](#verbosity) |
| `-h`, `--help` | Switch | Off | Show help |
| `--version` | Switch | Off | Show version |

## Syntax

- A value follows a space or `=`, as in `--forks 5` or `--forks=5`.
- One dash and two dashes are accepted for long names.
- When a flag that is not repeatable appears twice, the last one wins.
- Arguments that are not flags are errors.
- `--check` and `--syntax-check` cannot be combined.
- `--extra-vars` splits at the first `=`. The value is always a string.

## Environment variables and precedence

A flag beats its environment variable, which beats the default. An empty value
counts as unset.

| Flag | Environment variable |
| --- | --- |
| `--user` | `GEAR_SSH_USER` |
| `--ssh-key` | `GEAR_SSH_PRIVATE_KEY` |
| `--ssh-agent-socket` | `SSH_AUTH_SOCK` |
| `--known-hosts` | `GEAR_SSH_KNOWN_HOSTS` |
| `--ssh-port` | `GEAR_SSH_PORT` |
| `--roles` | `GEAR_ROLES_PATH`, separated like `PATH` |
| `--log` | `GEAR_LOG` |

For one host, the [inventory connection keys](./schema#connection-keys)
`gear_ssh_user`, `gear_ssh_port` and `gear_ssh_private_key` take precedence
over the corresponding flags and environment variables.

`--insecure-host-keys` disables host key verification for every host, even
those with `gear_ssh_host_key_checking: true`. Without the flag, Gear checks
each host's key unless its inventory setting is `false`.

Other settings have their own order:

| Setting | Strongest first |
| --- | --- |
| Execution order | `--execution-order`, play `execution_order`, `task` |
| Sudo user | Task `with.sudo`, enclosing blocks, play `sudo`, inventory `gear_sudo`, `--sudo` |

`--sudo` is the weakest sudo setting, not an override.

## SSH authentication

Gear chooses one method per host:

1. A private key, from `gear_ssh_private_key`, `--ssh-key` or its variable. The
   key must not need a passphrase.
2. Otherwise the ssh-agent, if its socket accepts a connection.
3. Otherwise the password in `gear_ssh_password`.

A failed method does not fall through to the next one.

## Selectors

`--limit` takes host and group names. `--tags` takes
[selection tags](../guide/task#two-kinds-of-tag). Both use the same grammar.
From tightest to loosest:

| Form | Selects |
| --- | --- |
| `(a OR b)` | Grouping |
| `NOT a` | Everything except `a` |
| `a AND b` | What both select |
| `a OR b` | What either selects |

The operators are upper case. Quote the expression for the shell.

```sh
gear -i inventory.yml -p playbook.yml --limit "web AND NOT web1"
```

- An unknown name is an error.
- `--limit` only narrows the groups of a play. `NOT` is relative to them.
- A play left with no hosts fails when it starts, after earlier plays have run.
  `--syntax-check` does not report this.
- With `--tags`, untagged tasks are left out. Handlers are not filtered.

## Execution modes

| Mode | Contacts hosts | Changes hosts |
| --- | --- | --- |
| Run | Yes | Yes |
| `--check` | When a task needs to look | No |
| `--syntax-check` | No | No |

`--syntax-check` loads the inventory, the playbook, imported files and roles,
and checks both selectors and `--extra-vars`. It cannot check anything that
depends on a variable's value, such as a templated name, or whether a host can
be reached. It needs no credentials and writes no log file. Tasks that `--tags`
would leave out are checked too. On success it prints
`syntax check passed: PATH`.

## Verbosity

Levels add up: `-v -v` equals `-vv`, and levels above three add nothing.

| Level | Terminal output adds |
| --- | --- |
| None | Banners, a status per host with changed fields, `!echo` messages, warnings, failures and the summary |
| `-v` | Commands that ran, and `!debug` tasks |
| `-vv` | Status lines of a `--check` preview |
| `-vvv` | Standard output and error of commands |

Under `--check`, per-host status lines therefore need `-vv`. Failed commands show
their retained streams even without `-v`. [Sensitive tasks](./modifiers#output)
hide command text and stdout at every level. Child stderr is still visible
on Gear's standard output. Gear writes its own errors to standard error.

The summary counts `ok`, `changed`, `failed`, `skipped` and `potential` for
each host. A preview counts predicted changes. `potential` counts previewed
commands that might notify a handler.

## Log file

`--log` creates or overwrites the file with one JSON object per line. Each has
`run_id`, `time`, `elapsed_seconds` and `kind`, and where known `playbook`,
`play`, `role`, `task` and `host`.

| `kind` | Recorded |
| --- | --- |
| `playbook_start`, `play_start`, `role_start`, `task_banner` | Progress |
| `task_status` | `verdict`, `changes`, `command`, `stdout`, `stderr`, `rc` |
| `task_check_status` | `verdict`, `changes`, `predicted_change`, `potential`, `message` |
| `task_failed` | `message`, `command`, `stdout`, `stderr`, `rc`, `ignored` |
| `task_echo`, `task_debug` | `verdict`, `message`, `iteration`, and `vars` for debug |
| `notification_preview` | The handler name in `message`, and `potential` |
| `host_connect_failed` | `error` |
| `warning`, `summary` | `message`, or `counts` per host |

In `task_check_status`, `verdict` is what Gear found on the host and
`predicted_change`, when present, is whether the task is expected to report a
change. A `notification_preview` with `potential: true` depends on a command
that did not run.

Empty fields are omitted. JSONL records permitted command data at every
verbosity, subject to capture and masking. It includes child stderr even for
sensitive tasks. Terminal truncation notices stay out of JSONL. `!debug`
needs `-v`. Treat the file as
[sensitive](../guide/template#shell-commands-and-secrets). If it cannot be
created, Gear warns and runs without it.

## Exit status

| Status | Meaning |
| --- | --- |
| `0` | Success, including failures covered by `and.errors: ignore` |
| `1` | Invalid input, a failed host, an abort or an interrupt |

The message goes to standard error after `error:`. A failed host does not stop
other hosts, and later plays still run. The playbook stops early on
`and.errors: abort`, or when every host of a play fails.
