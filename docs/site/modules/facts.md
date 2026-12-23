# Facts

## Overview

`!facts` reads information about a host and stores it in `gear_facts`.

## Parameters

| Name | Type | Required | Default | Constraints |
| --- | --- | --- | --- | --- |
| `gather` | Name or list of names | No | All facts | Names from the table below. A list cannot be empty |

| Name | Meaning | Read with |
| --- | --- | --- |
| `os_type` | Kernel name, lower case | `uname -srm` |
| `kernel` | Kernel release | `uname -srm` |
| `arch` | Machine architecture | `uname -srm` |
| `os_flavor` | Distribution `ID` | `/etc/os-release` |
| `os_family` | Distribution `ID_LIKE`, or `ID` without one | `/etc/os-release` |
| `os_release` | Distribution version | `/etc/os-release` |
| `os_release_major` | Version before the first dot | `/etc/os-release` |
| `os_release_minor` | Version after the first dot | `/etc/os-release` |
| `hostname` | Short host name | `hostname` |
| `fqdn` | Fully qualified host name | `hostname -f` |

## Behaviour

Gear runs only the commands that the requested names need. The facts named are
refreshed, facts gathered earlier are kept, and the whole set becomes
`gear_facts` for the rest of the run. It changes nothing.

Every value is a string. A version that the system does not define gives null
for `os_release_major` or `os_release_minor`.

A command that fails, fails the host. `and.errors` and `and.retry` do not apply.

With `with.delegate_to`, the delegated host is read but the facts are stored
for the original host. Facts it gathered earlier stay alongside, so gather every
name you need to avoid mixing two machines.

## Return values

The common fields are described in the
[result envelope](./#the-result-envelope). `changed` is always `false`.

`!facts` adds one field for **every fact gathered so far** for the host, not
only those this task named. Facts never gathered are absent.

| Result | Fact fields |
| --- | --- |
| Success | Yes |
| Skipped by a condition | No |
| Preview | Yes, read from the host |

## Check mode

Gathering only reads, so it happens under `--check` too and connects to the
host. The result has `check_mode: true` and real values.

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
- name: Describe the host
  groups: [local]
  post:
    - !facts
      name: Identify the machine
      gather: [os_type, arch]
    - !echo
      name: Show it
      msg: "{{ .gear_facts.os_type }} on {{ .gear_facts.arch }}"
```

```sh
gear -i inventory.yml -p playbook.yml
```

On a 64-bit Intel or AMD Linux machine it prints `linux on x86_64`.

## Notes

- Gathering everything runs `hostname -f`, which fails on some minimal systems.
  Name the facts you need.
- [The guide](../guide/fact) shows how to use facts in conditions.
