# Assert

## Overview

`!assert` fails the task unless conditions hold.

## Parameters

| Name | Type | Required | Default | Constraints |
| --- | --- | --- | --- | --- |
| `that` | String condition | One of these four | None | A single condition |
| `all` | List of conditions | One of these four | None | Not empty |
| `any` | List of conditions | One of these four | None | Not empty |
| `none` | List of conditions | One of these four | None | Not empty |
| `msg` | String, templated | No | None | Shown only on failure |

Give exactly one of `that`, `all`, `any` and `none`. Each condition uses the
[condition syntax](../guide/condition), without braces.

## Behaviour

| Key | Passes when | Stops at |
| --- | --- | --- |
| `that` | The condition is true | The only condition |
| `all` | Every condition is true | The first false one |
| `any` | At least one is true | The first true one |
| `none` | Every condition is false | The first true one |

Syntax is checked for every condition before any host is contacted. A
condition that cannot be evaluated, such as one reading a missing variable,
fails the host, and `and.errors` does not apply. Conditions after the stopping
point are not evaluated.

`!assert` does not contact the host and always reports `changed: false`.

## Return values

The common fields are described in the
[result envelope](./#the-result-envelope). `!assert` adds no fields of its own.

| Result | `failed` | `msg` |
| --- | --- | --- |
| Passed | `false` | No |
| Did not pass | `true` | Which check failed, after your `msg` if given |
| Skipped by a condition | `false` | No |

The failure text names the condition, for example
`assert: all[1] failed: gt .cpus 1`.

## Check mode

`!assert` runs under `--check`, and a failure stops the host just as when
applying. The result has no `check_mode` field. A condition that reads command
output must [allow for a skipped command](../guide/condition#skipped-results).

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
- name: Check the inputs
  groups: [local]
  vars:
    port: 8080
    environment: staging
  post:
    - !assert
      name: Check the port
      that: gt (int .port) 1024
      msg: "Port {{ .port }} is reserved"
    - !assert
      name: Check the environment
      any:
        - eq .environment "staging"
        - eq .environment "production"
    - !echo
      name: Continue
      msg: Inputs accepted
```

```sh
gear -i inventory.yml -p playbook.yml
```

It prints `Inputs accepted`. With `--extra-vars port=80` the first check fails:
`Port 80 is reserved: assert: condition failed: gt (int .port) 1024`.

## Notes

- A condition must be written as a string. A bare YAML `true` is rejected.
- [`!fail`](./fail) with `with.condition` fails when something *is* true.
