# Fail

## Overview

`!fail` fails the task on purpose, usually behind a condition.

## Parameters

| Name | Type | Required | Default | Constraints |
| --- | --- | --- | --- | --- |
| `msg` | String, templated | No | `fail: explicit failure` | None |

## Behaviour

Every time it runs, the task fails. By default the host runs no more tasks in
the play. [`and.errors`](../guide/failure#what-a-failure-does) can ignore the
failure or abort the run.

Without `with.condition`, every host that reaches the task fails. `!fail` does
not contact the host.

## Return values

The common fields are described in the
[result envelope](./#the-result-envelope). `!fail` adds no fields of its own.

| Result | `failed` | `msg` |
| --- | --- | --- |
| Run | `true` | The rendered message or the default |
| Skipped by a condition | `false` | No |

`changed` is `false`. A later task can only read a failed result if the failure
was ignored, or in a later play.

## Check mode

`!fail` runs under `--check` and fails the host just as when applying. The
result has no `check_mode` field.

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
- name: Guard the deployment
  groups: [local]
  vars:
    release: ""
  post:
    - !fail
      name: Require a release
      msg: Pass --extra-vars release=VERSION
      with:
        condition: eq .release ""
    - !echo
      name: Continue
      msg: "Deploying {{ .release }}"
```

```sh
gear -i inventory.yml -p playbook.yml --extra-vars release=1.2
```

It prints `Deploying 1.2`. Without `--extra-vars` the host fails with the
message and Gear exits with status 1.

## Notes

- To fail when something is *not* true, [`!assert`](./assert) reads better and
  says which check failed.
