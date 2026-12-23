# Facts

Facts describe a host. Gear gathers them only when a `!facts` task asks.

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
      name: Identify the system
      gather: [os_type, os_flavor, os_release_major]
    - !echo
      name: Show it
      msg: "{{ .gear_facts.os_flavor }} {{ .gear_facts.os_release_major }}"
    - !echo
      name: Note a recent Debian
      msg: Debian 12 or later
      with:
        condition: and (eq .gear_facts.os_flavor "debian") (ge (int .gear_facts.os_release_major) 12)
```

```sh
gear -i inventory.yml -p playbook.yml
```

On Debian 13 it prints `debian 13` and then the note. Other systems print their
own name and skip the note.

## Available facts

| Fact | Meaning | Example |
| --- | --- | --- |
| `os_type` | Kernel name, lower case | `linux` |
| `kernel` | Kernel release | `6.12.0-amd64` |
| `arch` | Machine architecture | `x86_64` |
| `os_flavor` | Distribution `ID` | `ubuntu` |
| `os_family` | Distribution `ID_LIKE`, or `ID` without one | `debian` |
| `os_release` | Distribution version | `24.04` |
| `os_release_major` | Version before the first dot | `24` |
| `os_release_minor` | Version after the first dot | `04` |
| `hostname` | Short host name | `web1` |
| `fqdn` | Fully qualified host name | `web1.example.com` |

Every value is a string. Where the system defines no version, `os_release` is
empty and the major and minor versions are null. Convert version numbers with
`int` before ordering them, and check for null first on systems that may lack
one. The distribution facts come from the host's
`os-release` file.

## Gathering

`gather` takes one name or a list. Without it, `!facts` gathers everything.
Each task refreshes the facts it names and keeps the others. Facts last for the
rest of the run, including later plays.

A fact that was never gathered is missing, and reading it is an error.

Facts are read-only, so `!facts` runs under `--check` too. It connects to the
host, unlike `!set` and `!echo`.

With [`with.delegate_to`](./task#modifiers), `!facts` reads the delegated host
but stores the result for the host that the task ran for.

There is no fact or variable holding the inventory name of a host. Set one in
the host's `vars` if a task needs it.

Next: [Execution](./execution).
