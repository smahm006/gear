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
| `and.errors` | Applies when the block itself fails |
| `and.notify` | Notifies once when the block reports a change |
| `save`, `report` | Act on the block's combined result |
| `and.retry`, `and.delay` | Not allowed |

A child that fails under `fail` or `abort` stops the rest of the block.

Tasks of a role also carry the tags of its `role.yml` and its role entry.
