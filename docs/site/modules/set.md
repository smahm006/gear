# Set

## Overview

`!set` assigns variables to a host while the playbook runs.

## Parameters

| Name | Type | Required | Default | Constraints |
| --- | --- | --- | --- | --- |
| `vars` | Mapping | Yes | None | Not empty. No `item` and no name starting with `gear_` |

A value can be any YAML value. Strings are templates, including those inside
lists and mappings, and keys in nested mappings must be strings.

## Behaviour

Every value is computed first, from the variables as they were before the task.
One assignment therefore cannot read another from the same task. If any value
fails to evaluate, nothing is assigned and the host fails.

A value that is [one action and nothing else](../guide/template#rendered-strings-and-typed-values)
keeps its type. Anything else in a string makes the result a string.

Each name is replaced whole, mappings included. The values last for the rest of
the run for that host. `--extra-vars` still wins over them.

`!set` changes nothing on a host and always reports `changed: false`.

## Return values

The common fields are described in the
[result envelope](./#the-result-envelope). With `save`, each assigned name also
appears as a field of the result.

| Result | Assigned fields |
| --- | --- |
| Success | Yes |
| Failed or skipped | No |

A variable named like an envelope field, such as `msg` or `changed`, is
assigned but left out of the saved result.

## Check mode

`!set` runs normally under `--check`, without contacting the host, so later
tasks see the values. The result has no `check_mode` field.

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
- name: Derive settings
  groups: [local]
  vars:
    port: 8080
  post:
    - !set
      name: Work out the addresses
      vars:
        admin_port: "{{ add .port 1 }}"
        url: "http://localhost:{{ .port }}"
    - !echo
      name: Show them
      msg: "{{ .url }} admin={{ .admin_port }}"
```

```sh
gear -i inventory.yml -p playbook.yml
```

It prints `http://localhost:8080 admin=8081`.

## Notes

- Saved results and facts have their own routes. You do not need `!set` to copy
  them. See [Variables](../guide/variable#runtime-values).
- [Sensitive assignments](../guide/template#shell-commands-and-secrets)
  register nested string values for masking across the run.
- A skipped `!set` leaves earlier values in place.
