# Conditions

A condition is one expression that is either true or false. It is written
without braces.

**Fragment** of a task list:

```yaml
- !shell
  cmd: test -r app.conf
  report:
    changed: false
  with:
    condition: eq .app_environment "production"
```

Gear evaluates it for each host, and for each item of a loop. A false condition
skips the task.

The same form is used by `report.changed`, `report.failed` and the `that`,
`all`, `any` and `none` keys of `!assert`.

## What is checked, and when

Before any host is contacted, Gear rejects syntax errors, unknown functions,
braces, `if`, `range` and assignments. The `--syntax-check` flag runs these
checks alone.

Variables are only known once the play runs. A missing variable, a comparison
of different types or a result that is not a boolean fails the host at that
task. `and.errors: ignore` does not apply to these errors.

## Missing, false and zero

A missing variable is an error, not false. Nothing is converted to a boolean
for you, so `.count` alone fails when `count` is `0`. Say what you mean:

| Intent | Condition |
| --- | --- |
| The variable exists | `defined "count"` |
| It is zero | `eq .count 0` |
| It is true | `.enabled` for a boolean |
| A list is empty | `eq (len .disks) 0` |
| It exists and matches | `and (defined "app.port") (eq .app.port 80)` |

`defined` takes the path as a quoted string, without the leading dot. A
variable set to null is defined.

`and` and `or` stop as soon as the answer is known, so the first test can
protect the second. Put the guard first.

## Conversions

Comparisons do not convert. `eq .port "8080"` fails when `port` is a number.
Extra variables, command output and most facts are strings.

| Function | Accepts |
| --- | --- |
| `int` | Numbers, truncated toward zero, and decimal integer strings |
| `float` | Numbers and numeric strings |
| `bool` | Booleans and exactly `"true"` or `"false"` |
| `string` | Strings, booleans and numbers |

**Fragment** of a task list, safe with `--extra-vars port=9000`:

```yaml
- !assert
  that: gt (int .port) 1024
```

`int` allows spaces and a newline around the digits, so it works on command
output. For text comparisons, use `trim` to drop the newline.

## Skipped results

A skipped task saves `skipped: true`. A skipped `!shell` saves no output, and
reading `out` from it is an error:

```text
probe.out is unavailable because the producing task was skipped
```

A task is skipped by a false condition, and `--check` skips every `!shell`
command. Test `skipped` first:

**Fragment** of a task list:

```yaml
- !shell
  name: Read the release
  cmd: cat release
  report:
    changed: false
  save: release
- !echo
  name: Announce an old release
  msg: Upgrade needed
  with:
    condition: and (not .release.skipped) (eq (trim .release.out) "1.0")
```

In a text parameter, use `if` for the same guard:

```yaml
msg: "{{ if .release.skipped }}unknown{{ else }}{{ trim .release.out }}{{ end }}"
```

Next: [Facts](./fact).
