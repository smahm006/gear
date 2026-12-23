# Gear

Gear runs YAML playbooks on Linux machines locally or over SSH. Use one
playbook to run commands across an inventory and report the outcome on
each host.

Gear is built on four ideas.

- **Agentless.** A single static binary runs on your machine and talks to the
  rest over SSH. Nothing is installed on the hosts you manage.
- **Simple.** Playbooks are YAML, and the hosts you already reach over SSH
  need nothing more than a shell and the standard Linux utilities.
- **Reusable.** Tasks group into roles that other playbooks call with
  different variables, so one definition serves many machines.
- **Previewable.** Use `--check` to inspect commands before running them.
  Shell tasks run on every apply. Write the command to check the current
  state and tell Gear which output means something changed.

## Contents

- [Build and install](#build-and-install)
  - [Build from source](#build-from-source)
  - [Install for your user](#install-for-your-user)
- [Get started](#get-started)
  - [1. Choose the hosts](#1-choose-the-hosts)
  - [2. Write a playbook](#2-write-a-playbook)
  - [3. Define the role](#3-define-the-role)
  - [4. Preview the run](#4-preview-the-run)
  - [5. Apply the playbook](#5-apply-the-playbook)
- [Write an inventory](#write-an-inventory)
  - [A single host](#a-single-host)
  - [A list](#a-list)
  - [A mapping](#a-mapping)
- [Variables and expressions](#variables-and-expressions)
- [Task results and execution](#task-results-and-execution)
- [Interfaces](#interfaces)
  - [Command line](#command-line)
  - [Terminal UI (coming soon)](#terminal-ui-coming-soon)
- [Learn more](#learn-more)
- [Development](#development)
- [Uninstall](#uninstall)
- [License](#license)

## Build and install

### Build from source

Install Go 1.27 or later and GNU Make. From the repository root, run

```sh
make build
./bin/gear --version
```

### Install for your user

Copy the binary to your local executable directory.

```sh
mkdir -p "$HOME/.local/bin"
install -m 755 bin/gear "$HOME/.local/bin/gear"
```

If that directory is missing from your `PATH`, add the following line to
your shell profile and open a new terminal.

```sh
export PATH="$HOME/.local/bin:$PATH"
```

## Get started

Follow this example in an empty directory. It creates a log file that only
your user can read and write.

### 1. Choose the hosts

An inventory groups machines by name so you can target a whole group from a
playbook. Save the following as `inventory.yml`. The playbook below targets
the `local` group.

```yaml
local:
  hosts: localhost
```

Gear runs tasks directly on `localhost` and uses SSH for every other host.
Remote hosts need a shell and standard Linux utilities.

### 2. Write a playbook

A playbook lists one or more plays. Each play selects inventory groups and
runs up to three sections in order.

1. `pre` runs setup tasks or checks prerequisites.
2. `roles` runs reusable collections of tasks in the order you list them.
3. `post` runs follow-up tasks on hosts that are still active.

Save this play as `playbook.yml`. It checks that you can write to the
current directory, asks the `private_log` role to manage `deploy.log`,
then prints the file size in bytes.

```yaml
- name: Prepare the deployment log
  groups: [local]
  pre:
    - !shell
      name: Check that the directory is writable
      cmd: test -w .
      report:
        changed: false
  roles:
    - role: private_log
      vars:
        log_path: deploy.log
  post:
    - !shell
      name: Check the log size
      cmd: wc -c < deploy.log
      report:
        changed: false
```

### 3. Define the role

Gear looks for roles in a `roles/` directory beside the playbook. Create the
directory for the role and its tasks.

```sh
mkdir -p roles/private_log/tasks
```

In `roles/private_log/role.yml`, list the files Gear should load from the
role's `tasks/` directory.

```yaml
tasks:
  - log.yml
```

Save the following task as `roles/private_log/tasks/log.yml`. The command
checks permissions before it makes a change. Another play can
reuse this role by passing a different `log_path`.

```yaml
- !shell
  name: Keep the log private
  cmd: |
    umask 077
    log="{{ .log_path }}"
    if [ "$(stat -c %a -- "$log" 2>/dev/null)" != 600 ]; then
      touch -- "$log" && chmod 0600 -- "$log" && echo updated
    fi
  report:
    changed: eq .out "updated\n"
```

### 4. Preview the run

Preview the three commands without running them.

```sh
gear -i inventory.yml -p playbook.yml --check -vv
```

### 5. Apply the playbook

Run the playbook with `-vvv` to see the command output.

```sh
gear -i inventory.yml -p playbook.yml -vvv
```

Run the same command again. The summary should show `changed=0`. Gear leaves
the file alone when its permissions match. Both shell checks run every time.
Setting `report: {changed: false}` keeps them out of the change count.

## Write an inventory

The walkthrough used the shortest form of `hosts`. Gear accepts three, and
each group may use whichever suits it.

### A single host

A bare name targets one machine.

```yaml
local:
  hosts: localhost
```

### A list

A list works well when several hosts share the same settings. You can mix
plain names with entries that override a setting for one machine.

```yaml
web:
  hosts:
    - web01.example.com
    - web02.example.com
    - web03.example.com:
        vars:
          gear_ssh_port: 2222
```

### A mapping

A mapping makes per-host settings easier to scan. Use `vars` for Gear
variables and `env` for environment variables passed to commands. Leave a
host's entry empty to use the defaults.

```yaml
web:
  hosts:
    web01.example.com:
    web02.example.com:
      vars:
        gear_ssh_user: deploy
      env:
        APP_ENV: staging
```

A host may be listed in several groups and its settings are merged. For both
`vars` and `env`, a host's own value wins, then the value from its nearest group.

## Variables and expressions

Play `vars_files` paths are literal and relative to the playbook. Later files
override earlier ones. Inline `vars` win over files. Mappings merge recursively,
while lists, scalars and explicit null replace weaker values. A shell `save`
replaces the entire named value for that host and persists across plays.
Repeated `--extra-vars key=value` arguments supply strings and the last value
for a key wins, even over a save.

Use `defined "cpu.out"` to test whether a path exists, including when its value
is null. Conditions require a boolean. For example, `and (defined "enabled")
(bool .enabled)` guards the lookup and converts a CLI string. A template in a
variable definition stays literal. Gear evaluates expressions in module
parameters and conditions.

| Helper | Conversion and limits |
| --- | --- |
| `int` | Accepts integers, finite floats truncated toward zero, or decimal strings with optional surrounding whitespace. The result must fit a signed 64-bit integer. |
| `float` | Accepts numbers or numeric strings with optional surrounding whitespace. The result must be finite and fit a 64-bit float. |
| `bool` | Accepts booleans and the exact strings `true` and `false`. |
| `string` | Accepts strings, booleans and finite numbers within the supported ranges. |

Arithmetic requires numbers. Integer division truncates toward zero and
`mod` takes integers only. A float operand promotes arithmetic to floating
point. Overflow, non-finite results and zero divisors are errors. `ceil`,
`floor` and `round` return signed 64-bit integers. Halfway values round away
from zero, so `round -2.5` gives `-3`.

## Task results and execution

Use `save: cpu` to make the final result available to later tasks on the
same host. An executed shell supplies `.cpu.rc`, `.cpu.out` and `.cpu.err`.
In `--check`, Gear previews the command and counts it as skipped. A false
condition also replaces any previous save with a skipped result. Guard
dependent tasks with `with: {condition: "not .cpu.skipped"}`.

Use `report.changed` and `report.failed` to classify the result of each
attempt. Both expressions see the same original values. For example,
`and: {retry: 2, delay: 3, errors: ignore}` permits three attempts with
three seconds between them. The default delay is one second. After the
last failure, `ignore` continues with a visible failed result, `fail`
(the default) drops the host for this play, and `abort` stops the playbook.
Connection and template errors remain fatal to the affected host.

Gear exits with status 1 if any host failed in any play, even when the other
hosts finished. Failures ignored with `errors: ignore` do not count.

`with.delegate_to` selects the execution target. The original host keeps
its variables and owns the result. **A templated target can run commands
on the controller** through `localhost` or any local inventory alias.
Treat remote values used in delegation and commands as untrusted.
An explicit inventory entry for `localhost` takes precedence over the
built-in local target.

The effective `gear_sudo` comes from task `with.sudo`, play `sudo`, the
target's inventory `gear_sudo`, then `--sudo USER`, in that order.
Use YAML `false` to disable inherited escalation for that scope.

`!set` assigns one or more runtime variables from `vars`, a non-empty
mapping. Every assignment evaluates against the same pre-task values,
regardless of mapping order, and none of them commit unless all of them
succeed. A quoted single expression such as `"{{ int .cpu.out }}"` keeps
its native type; surrounding text always renders to a string. Nested
lists and mappings resolve the same way. `!set` never dials a target,
runs under `--check` and reports unchanged by default. The loop binding
`item` and names beginning with `gear_` are reserved for both `!set` and
`save`. In a saved result, common fields such as `changed` retain their
outcome values even if you assign a variable with the same name.

`!facts` reads the target only when requested. Omit `gather` for all facts
or supply a name or non-empty list to refresh part of `gear_facts`.
A skipped or failed refresh leaves previously gathered values intact.

`!echo` displays its message by default. At `-v` and above, `!debug` shows
its message, selected dotted paths, or the entire effective host variable
map when both arguments are omitted. Loop iterations are numbered from
one. Hidden debug tasks still evaluate their inputs and count toward the
summary. Rendered commands, error details, saved results, debug dumps
and JSONL logs can expose credentials. Gear does not redact them.

`!fail` stops a host by default. `!assert` checks one condition with `that`
or a non-empty list with `all`, `any` or `none`. Its optional `msg` renders
only on failure, alongside the failing expression or alternatives.
Both controls run under `--check` and follow the usual error policy.

## Interfaces

### Command line

`gear` is the command line interface, and today it is the only one. Pass an
inventory with `-i`, a playbook with `-p`, add `--check` to preview and
repeat `-v` to raise the detail. Run `gear --help` for the full list of
options.

By default, every host finishes a task before any starts the next.
Set `execution_order: host` on a play to let each host advance through its
tasks and roles independently. Every play waits for all hosts to finish.
Pass `--execution-order task` or `--execution-order host` to override all
plays. The concurrency limit defaults to `--forks 20`.

### Terminal UI (coming soon)

A terminal user interface for following playbook runs is planned.

## Learn more

See the [examples](examples/) for roles, variables and conditions.

## Development

`make test` runs the dependency-free unit suite. `make test-integration` and
`make test-system` add real SSH and VM proofs and need Docker or Vagrant
respectively. `make test-all` runs all three in that order, even under
parallel make. See [tests/README.md](tests/README.md) for what each level
covers.

## Uninstall

Remove the installed binary. Your inventories and playbooks stay in place.

```sh
rm "$HOME/.local/bin/gear"
```

## License

Gear is inspired by [JetPorch](https://github.com/jhawkesworth/jetporch_docs) and distributed under the [Apache License 2.0](LICENSE).

Copyright (c) 2026 Sohaib Mahmood
