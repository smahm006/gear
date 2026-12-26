# Results

`save` stores a task's result as a mapping. Read its fields as `.name.field`.

## Common fields

| Field | Type | Present |
| --- | --- | --- |
| `changed` | Boolean | Always |
| `failed` | Boolean | Always |
| `skipped` | Boolean | Always |
| `skip_reason` | `condition`, `check_mode` or `empty_items` | When Gear skipped the task for one of these reasons |
| `changes` | List of strings | When fields differ from the desired state |
| `msg` | String | When the task has a message |
| `check_mode` | `true` | On results produced by a preview |
| `attempts` | Integer | When `and.retry` is above 0 and the module ran |
| `results` | List or mapping | Saved [loops](#loops) and [blocks](#blocks) |

`!set`, `!echo`, `!debug`, `!fail` and `!assert` run normally under `--check`.

## Module fields

| Field | Type | Module | Present |
| --- | --- | --- | --- |
| `rc` | Integer exit status | [`!shell`](../modules/shell) | The command ran |
| `out` | String, standard output | `!shell` | The command ran |
| `err` | String, standard error | `!shell` | The command ran |

`out` and `err` contain only retained bytes. A limit can split a line or a
multibyte character. Gear displays truncation notices separately and adds
no count fields to the result. With [`capture: none`](./modifiers#output),
`out` is empty after execution. Sensitive tasks keep their real values for
reports, templates and later tasks.

[`!set`](../modules/set) results also carry the assigned names, and
[`!facts`](../modules/facts) results carry the gathered facts. See each module
page for exact values.

## Skipped results

A skipped task replaces whatever an earlier task saved under the same name. A
task left out by `--tags` saves nothing. A skipped result has no `rc`, `out` or `err`. Reading one is an error:

```text
probe.out is unavailable because the producing task was skipped
```

| Cause | `changed` | `skip_reason` |
| --- | --- | --- |
| False condition | `false` | `condition` |
| Empty loop | `false` | `empty_items` |
| Command under `--check` | `false` | `check_mode` |

Guard with `skipped` before reading a field that may be absent:

**Fragment** of a task list:

```yaml
with:
  condition: and (not .probe.skipped) (eq .probe.rc 0)
```

## Loops

A saved loop has `changed`, `failed`, `skipped` and `results`. Without
`with.key`, `results` is a list in loop order. With `with.key`, or over a
mapping, it is a mapping from key to entry. Each entry is a full result with an
added `item`.

**Fragment** showing the saved shape of a two-item loop:

```yaml
changed: true
failed: false
skipped: false
results:
  - item: a
    changed: true
    failed: false
    skipped: false
  - item: b
    changed: false
    failed: false
    skipped: true
    skip_reason: condition
```

`changed` or `failed` is true if any entry is. `skipped` is true only when all
entries were skipped, and then the loop itself has no `skip_reason`. An empty
loop has one, with an empty `results`. A loop stopped by a failure keeps the
entries that ran. When a block loops, each entry holds that iteration's
`results`, keyed by child `save` name.

## Blocks

A saved block has `changed`, `failed`, `skipped` and `results`. `results` maps
the `save` name of each direct child that ran to its result. Children without
`save` count toward the block's status but have no entry. Each child's `save`
also stays available on the host under its own name. A block skipped by
its condition has an empty `results` and `skip_reason: condition`.

Read a child as `.block_name.results.child_name.field`. An entry is absent when
an earlier failure stopped the block.
