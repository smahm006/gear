# Echo

## Overview

`!echo` prints a message for each host.

## Parameters

| Name | Type | Required | Default | Constraints |
| --- | --- | --- | --- | --- |
| `msg` | String, templated | Yes | None | Not empty |

## Behaviour

The message is printed at every verbosity. `!echo` does not contact the host
and always reports `changed: false`.

A template that cannot be evaluated fails the host, and `and.errors` does not
apply.

## Return values

The common fields are described in the
[result envelope](./#the-result-envelope). `!echo` adds no fields of its own.

| Result | `msg` |
| --- | --- |
| Success | The rendered message, unless it renders to nothing |
| Skipped | No |

## Check mode

`!echo` runs normally under `--check`. The result has no `check_mode` field.
Use `gear_check_mode` to word the message for a preview.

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
- name: Say what happens
  groups: [local]
  post:
    - !echo
      name: Announce
      msg: "{{ if .gear_check_mode }}Would deploy{{ else }}Deploying{{ end }} {{ .item }}"
      with:
        items: [web, worker]
```

```sh
gear -i inventory.yml -p playbook.yml
```

It prints `Deploying web` and `Deploying worker`.

## Notes

- Messages reach the terminal and any `--log` file. Do not put secrets in them.
- To inspect variables, use [`!debug`](./debug).
