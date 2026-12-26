# Debug

## Overview

`!debug` shows variables, or a message, only when you ask for detail with `-v`.

## Parameters

| Name | Type | Required | Default | Constraints |
| --- | --- | --- | --- | --- |
| `vars` | Path or list of paths | No | Every variable | Dotted paths such as `limits.cpu`, made of letters, digits, `_` and `-`. A list cannot be empty |
| `msg` | String, templated | No | None | Cannot be combined with `vars` |

With neither, `!debug` shows **every** variable.

## Behaviour

Output appears with `-v` or more. Without it, the task is not shown, but it is
still evaluated: a missing path or variable fails the host at any verbosity,
and `and.errors` does not apply.

`!debug` does not contact the host and always reports `changed: false`.

## Return values

The common fields are described in the
[result envelope](./#the-result-envelope). `!debug` adds no fields of its own.
The variables it shows are **not** saved.

| Form | `msg` |
| --- | --- |
| `msg` | The rendered message, unless it renders to nothing |
| `vars` or neither | No |
| Skipped | No |

## Check mode

`!debug` runs normally under `--check`. The result has no `check_mode` field.

## Examples

**Runnable input.** Save these two files in a new, empty directory. It runs on
`localhost` and changes nothing.

`inventory.yml`

```yaml
local:
  hosts: localhost
```

`playbook.yml`

```yaml
- name: Inspect values
  groups: [local]
  vars:
    limits:
      cpu: 2
      memory: 512
  post:
    - !debug
      name: Show the CPU limit
      vars: [limits.cpu]
```

```sh
gear -i inventory.yml -p playbook.yml -v
```

It shows `limits.cpu: 2`.

## Notes

- Select paths explicitly. [Masking](../guide/template#shell-commands-and-secrets)
  covers known strings. Other variables can reach the terminal and JSONL.
- A key that contains a dot cannot be selected. Use `msg` with `index`. See
  [Templates](../guide/template#reading-collections).
