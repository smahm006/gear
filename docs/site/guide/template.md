# Templates

Gear uses Go's template syntax. An **action** in double braces is replaced by
its value, computed for each host.

**Fragment** of a task list:

```yaml
- !echo
  name: Show the settings filename
  msg: "{{ .app_environment }}.conf"
```

Quote a value that starts with `{{`, or YAML reads the braces as a mapping.

## Where templates work

| Accepts templates | Value |
| --- | --- |
| `!shell` `cmd` | Text |
| `msg` of `!echo`, `!debug`, `!fail`, `!assert` | Text |
| `!set` `vars` | Typed, including inside lists and mappings |
| `with.delegate_to`, `and.notify` | Text |

Everything else is literal, including `name`, tags and variable
definitions. `with.condition`, `report` and `!assert` checks are
[conditions](./condition), written without braces. `with.items` takes a list, a
mapping or the bare name of a variable, such as `items: packages`.

## Rendered strings and typed values

Most parameters are text, so the result is a string.

A `!set` value keeps its type when it is **one action and nothing else**. Any
surrounding text, even a space, makes it a string. With `port: 8080` and
`disks: [sda]`:

| `!set` value | Result |
| --- | --- |
| `"{{ .port }}"` | Number `8080` |
| `"{{ .port }} "` | String `"8080 "` |
| `"{{ .disks }}"` | List |
| `"disks: {{ .disks }}"` | String `"disks: [sda]"` |
| `"{{ gt .port 80 }}"` | Boolean `true` |
| `8080` | Number `8080` |
| `"8080"` | String `"8080"` |

The difference matters to conditions, which do not compare a string with a
number.

## Reading collections

| To read | Write |
| --- | --- |
| A key of a mapping | `.limits.cpu` |
| A key containing `-` or `.` | `index .labels "app.kubernetes.io/name"` |
| A list element, counting from 0 | `index .disks 0` |
| A nested element | `index .limits "disks" 0` |
| The number of elements | `len .disks` |
| Whether something is present | `contains .disks "sda"` |

A missing variable, key or index is an error. Gear never prints a placeholder
such as `<no value>`.

## Functions

| Purpose | Functions |
| --- | --- |
| Compare | `eq`, `ne`, `lt`, `le`, `gt`, `ge` |
| Combine | `and`, `or`, `not` |
| Test presence | `defined` |
| Convert | `int`, `float`, `bool`, `string` |
| Calculate | `add`, `sub`, `mul`, `div`, `mod`, `min`, `max`, `ceil`, `floor`, `round` |
| Text | `lower`, `upper`, `trim`, `trim_start`, `trim_end`, `replace`, `split`, `join`, `starts_with`, `ends_with` |
| Collections | `len`, `index`, `contains` |

Other Go template functions, such as `printf`, are not available. An unknown
function or an unbalanced brace is reported before any host is contacted.

Text parameters may also use Go's `if` and `range`:

**Fragment** of a task list:

```yaml
- !echo
  msg: "{{ if .gear_check_mode }}Would reload{{ else }}Reload{{ end }} the service"
```

## Shell commands and secrets

A template inserts a value **as it is**. In `!shell` `cmd` the shell then reads
it, and there is no quoting function. With this task:

**Fragment** of a task list:

```yaml
- !shell
  cmd: echo {{ .label }}
```

the value `x; rm -r data` runs a second command. Quotes written around the
action do not help against a value that contains a quote. Only insert values
you control. Treat `--extra-vars`, saved command output and facts from a host
you do not trust as unsafe.

### Keeping a saved value private

Use [`output.sensitive`](../reference/modifiers#sensitive-tasks) on the task
that produces a secret. This fragment uses a synthetic token.

```yaml
- !shell
  cmd: printf demo-token
  output: {capture: 1KiB, sensitive: true}
  save: issued
- !assert
  with: {condition: not .issued.skipped}
  that: eq .issued.out "demo-token"
- !echo
  with: {condition: not .issued.skipped}
  msg: "Issued {{ .issued.out }}"
```

The assertion reads the original value. The message shows `Issued ********`.
During preview the shell is skipped, so both consumers check `skipped`.

Gear masks known strings across all hosts for one invocation, including in
diagnostics and JSONL. It registers effective inventory password strings
even for unused hosts. It also registers string values nested in sensitive
`!set` assignments and the final captured stdout of a sensitive shell, even
on failure. Earlier retries and discarded bytes do not supply values.

- Matching strips outer CR and LF for comparison. Exact substrings count.
  Overlapping or adjacent matches become one `********`. A short password can
  obscure unrelated text. Encoded copies and fragments can still appear.
- Quote `gear_ssh_password`. Gear rejects an inventory where it is a number or
  boolean, since only strings are masked. Map keys, key file paths and names such as `db_password`
  do not by themselves register a secret.
- **Child stderr bypasses masking**, even for known strings. It can reach
  the terminal and log. Keep credentials out of diagnostics, names and input
  files. Invalid playbook excerpts can expose literals before a task runs.
- Masking protects displayed copies. It cannot protect process arguments,
  files, saved data or output already published. Limit `!debug` to the paths
  you need and protect the log.

Next: [Conditions](./condition).
