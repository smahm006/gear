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
`save`, `report` and [`output.sensitive`](../reference/modifiers#output) work with every module. See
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

## Writing a module

Start with `internal/tasks/modules/shell.go` for an imperative command or
`facts.go` for read-only discovery. Register the YAML tag in
`internal/tasks/tag.go`. Decode strictly through `yamlx` and validate fields
and template syntax at load time. Syntax checking must work offline.

### One Action per attempt

1. Keep the validated `engine.Module` immutable. Implement `NeedsConnection`
   according to whether the module uses the target. A passive operation can
   still need SSH. Local controls must work without it.
2. After the condition passes, `Evaluate` builds a fresh Action for this
   host, loop item and attempt. Resolve parameters through `templatex.Resolver`
   and check `Err()` before returning. Use `Secret` for secret parameters.
   Register generated secrets with the supplied registry as soon as known.
   Keep observations and resolved arguments on the Action.
3. Gear connects if required and calls `Query`. Inspect without changing
   managed state. Return `exchange.NewQueryVerdict` with a `TaskRequest`.
   Put observations in `Observed` and differences in `Changes`. Embed
   `engine.BaseAction` and implement only operations the query can select.

| Verdict | Apply | Check |
| --- | --- | --- |
| `NeedsNothing` | Return observations | Return observations |
| `NeedsCreation`, `NeedsModification`, `NeedsRemoval` | Call `Create`, `Modify` or `Remove` | Preview differences |
| `NeedsExecution` | Call `Execute` | Skip without command results |
| `NeedsPassive` | Call `Passive` | Call `Passive` |

Return `exchange.NewQueryFailure` with a failed response for a reportable
discovery failure. Neither mode dispatches an operation or publishes partial
assignments. Gear applies reports, retries with fresh evaluation, then applies
failure policy. Return a Go error for terminal problems such as transport
loss. Preserve the cause and let the engine decide whether work can continue.

### Capturing command data

Pass the capture policy explicitly to `conn.Execute`. Use `CaptureComplete`
for observations that must parse in full, `CaptureDiscard` for exit-only
checks and `CaptureBounded` for a prefix. Keep user capture choices local to
the task. Stderr has an independent 64 KiB cap. Complete reads can exhaust
memory, so narrow the query where possible.

Keep process output separate from transport errors and display notices.
Never write secrets to child stderr. Preserve real values in results and
apply disclosure rules to event copies. A lost reply can follow a successful
write. Never replay a command on transport loss.
