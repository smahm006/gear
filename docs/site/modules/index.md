# Modules

A module does the work of a task. You choose it with a YAML tag, such as
`!shell`.

## Available modules

| Tag | Purpose | Contacts the host |
| --- | --- | --- |
| [`!shell`](./shell) | Run a shell command | Yes |
| [`!set`](./set) | Assign variables while the playbook runs | No |
| [`!facts`](./facts) | Gather information about a host | Yes |
| [`!echo`](./echo) | Display a message | No |
| [`!debug`](./debug) | Inspect variables or a rendered message | No |
| [`!fail`](./fail) | Fail a task on purpose | No |
| [`!assert`](./assert) | Check that conditions hold | No |

`!block` is not a module. It is task structure that groups other tasks. See
[Blocks](../guide/task#blocks).

## What every task accepts

Each page lists only the module's own parameters. `name`, `with`, `and`,
`save` and `report` work with every module. See
[Tasks](../guide/task#modifiers). An unknown parameter is an error before any
host is contacted.

## The result envelope

`save` stores a result for the host. These fields are common to all modules,
and a module adds its own beside them.

| Field | Type | Present |
| --- | --- | --- |
| `changed` | Boolean | Always |
| `failed` | Boolean | Always |
| `skipped` | Boolean | Always |
| `skip_reason` | `condition`, `check_mode` or `empty_items` | When skipped, except on a loop whose items were all skipped |
| `check_mode` | `true` | Under `--check`, when skipped or when the task inspected the host |
| `changes` | List of strings | When the module names what differs |
| `msg` | String | When there is a message |
| `attempts` | Number | When `and.retry` is above zero and the task was attempted |
| `results` | List or mapping | On loops and blocks |

A skipped task still saves a result. When a condition skips it, the module
never runs, so the result holds `changed`, `failed`, `skipped`, `skip_reason`
and, under `--check`, `check_mode`. A block skipped by its condition, and a
loop with no items, also have an empty `results`. In any other loop the
condition is checked for each item.

An error that stops Gear carrying out the task, such as a lost connection or a
missing variable, saves nothing. See
[Failures](../guide/failure#errors-that-cannot-be-ignored).

[`report`](../guide/failure#deciding-the-outcome) can override `changed` and
`failed`.
