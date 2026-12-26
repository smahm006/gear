# Modifiers

These keys work on every module. [`!block`](#blocks) accepts most of them.

## `with`

| Key | Type | Default | Meaning |
| --- | --- | --- | --- |
| `condition` | [Expression](./functions#conditions) | Run | Skip the task when false |
| `items` | List, mapping or variable path | No loop | Run once per element |
| `key` | Field name, or `item` | List results | Key a loop's saved results |
| `tags` | List of names | None | Names for `--tags` |
| `sudo` | User name or `false` | Inherited | Run as that user, or without sudo |
| `delegate_to` | Host name, may be a template | The host itself | Run on another inventory host, or `localhost` |
| `subscribe` | Literal name | None | [Handlers](../guide/handlers) only |

### Loops

`items` is a literal list, a literal mapping, or the name of a variable that
holds one, such as `packages` or `app.ports`. Each element is `.item`. For a
mapping, `.item.key` and `.item.value` are set, and entries run in key order.

`key` applies to lists only. Name a field of each item, or `item` to use the
value itself. Keys must be scalar, not null and unique as strings.

A condition is evaluated for every element. An empty source skips the task with
`skip_reason: empty_items`.

## `and`

| Key | Type | Default | Meaning |
| --- | --- | --- | --- |
| `errors` | `fail`, `ignore` or `abort` | `fail` | What a failure does |
| `retry` | Integer, 0 or more | `0` | Extra attempts after a failure |
| `delay` | Seconds, 0 or more | `1` | Pause between attempts. Requires `retry` |
| `notify` | Name, may be a template | None | Handlers to run after a change |

| `errors` | Effect |
| --- | --- |
| `fail` | The host leaves the current play |
| `ignore` | The host continues. The result still says `failed` |
| `abort` | All hosts stop and no later play starts |

Errors in conditions, templates and connections are not ignored. See
[Failures](../guide/failure).

## `output`

Put `output` beside `save`. The two settings are independent.

| Key | Applies to | Default |
| --- | --- | --- |
| `capture` | `!shell` and `!block` | First 64 KiB of stdout |
| `sensitive` | Every task and block | `false` |

### Capture sizes

| Value | Stdout retained |
| --- | --- |
| `none` | Empty string. Gear drains the stream |
| `full` | All bytes, limited by available memory |
| Positive decimal integer | That many bytes |
| Integer with `K` or `KiB` | Count times 1,024 bytes |
| Integer with `M` or `MiB` | Count times 1,048,576 bytes |
| Integer with `G` or `GiB` | Count times 1,073,741,824 bytes |

Suffixes ignore case. `10mib` and `10M` both allow 10,485,760 bytes.
Use whole positive counts without signs, leading zeros or spaces. Gear rejects
fractions, overflow and units such as `KB`, `MB` and `GB`. Stderr always keeps
its own first 65,536 bytes. See [saved streams](./results#module-fields).

The nearest explicit capture setting wins. A shell can override its block.
Other modules ignore inherited capture and reject an explicit one.
Fact gathering still reads complete observations.

### Sensitive tasks

Use a YAML boolean. `true` hides payloads, including command text and stdout,
in previews, failures, terminal output and JSONL. Names, status and exit codes
remain visible. **Child stderr can still contain secrets.** See
[masking limits](../guide/template#shell-commands-and-secrets).

Protection applies down through nested blocks even if a child sets `false`.
A sensitive child also protects its payload in aggregate results. Handlers
use their own settings and enclosing blocks for both preview and execution.
Neither setting comes from the notifying task.

## `save`

A variable name for the [result](./results), kept for this host. `item` and
names starting with `gear_` are refused. Direct children of a saved block need
distinct `save` names.

## `report`

| Key | Type | Meaning |
| --- | --- | --- |
| `changed` | Boolean or [expression](./functions#conditions) | Whether the task changed something |
| `failed` | Boolean or expression | Whether the task failed |

`report` only judges a result. It cannot make Gear write anything, and it cannot
hide a connection or template error.

Expressions can read the result's fields by name, such as `eq .rc 2`, along
with the host's variables. A skipped task keeps its own outcome, except that a
previewed change can still be reported. See
[Previewing changes](../guide/preview).

## Blocks

A block's settings reach the tasks inside, including nested blocks.

| Key on `!block` | Inherited behaviour |
| --- | --- |
| `with.condition` | Evaluated once on entry. False skips the whole block |
| `with.items` | Repeats the block. Children see `.item` unless they loop |
| `with.tags` | Added to each child's own tags |
| `with.sudo` | Nearest setting wins: task, inner block, outer block |
| `with.delegate_to` | Nearest setting wins, in the same way |
| `with.subscribe` | Makes the whole block a handler |
| `output` | [Nearest capture and inherited sensitivity](#output) |
| `and.errors` | Applies when the block itself fails |
| `and.notify` | Notifies once when the block reports a change |
| `save`, `report` | Act on the block's combined result |
| `and.retry`, `and.delay` | Not allowed |

A child that fails under `fail` or `abort` stops the rest of the block.

Tasks of a role also carry the tags of its `role.yml` and its role entry.
