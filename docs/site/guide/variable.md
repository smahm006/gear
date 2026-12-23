# Variables

A variable is a named value that tasks read with `.name`. Every host in a play
has its own set, so one task can see different values on different hosts.

## Sources and precedence

From weakest to strongest:

| Source | Set with | Visible to |
| --- | --- | --- |
| Play defaults | `defaults` on the play | Tasks and handlers of the play |
| Role defaults | `defaults` in `role.yml` | That role |
| Role variables | `vars` in `role.yml` | That role |
| Role inputs | `vars` in the play's `roles` entry | That invocation of the role |
| Group variables | `vars` on an inventory group | Hosts in the group |
| Host variables | `vars` on an inventory host | That host |
| Imported files | `vars_files` on the play, later files last | Hosts in the play |
| Play variables | `vars` on the play | Hosts in the play |
| Runtime values | `!set`, `!facts` and `save` | That host, for the rest of the run |
| Extra variables | `--extra-vars name=value` | Every host in every play |

A nearer inventory group overrides its parent. See
[Inventory](./inventory#nested-groups).

The first four rows only fill gaps. A role cannot override a value that the
inventory or the play already sets. See [Roles](./role#role-inputs).

Gear prints a warning when a name is set at two of these levels: group, host,
imported file, play, runtime and extra variables. The warning names the winner.

## How mappings combine

Mappings merge key by key. Lists, strings, numbers, booleans and null replace
the weaker value whole. With these two sources:

**Fragment** of an inventory group and an imported file:

```yaml
# inventory group vars
limits: { cpu: 1, mem: 2, disks: [sda, sdb] }

# vars_files
limits: { mem: 4, disks: [sdc] }
```

a task sees `cpu` as `1`, `mem` as `4` and `disks` as `[sdc]`.

Runtime values are the exception. `!set`, `!facts` and `save` replace the whole
variable. Setting `limits` to `{ cpu: 9 }` at run time leaves no `mem`.

## Extra variables

```sh
gear -i inventory.yml -p playbook.yml --extra-vars port=9000
```

Repeat the flag for more names. The value is always a string, so convert it
before comparing it with a number. See [Conditions](./condition#conversions).

An extra variable wins everywhere. A later `!set` or `save` of the same name
has no visible effect while the flag is present.

Variables in the inventory, the playbook and imported files are not templates.
A value such as `"{{ .port }}"` stays exactly that text. Only
[`!set`](#assigning) evaluates its values.

## Runtime values

Runtime values belong to one host. They last for the whole run, so a later play
sees what an earlier one saved for that host, even from inside a role. Other
hosts do not see them.

### Assigning

`!set` assigns variables. All values are computed before any is assigned, so
one assignment cannot read another from the same task.

**Fragment** of a task list:

```yaml
- !set
  vars:
    listen_port: "{{ add .port 1 }}"
    listen_url: "http://localhost:{{ .port }}"
```

`listen_port` is a number and `listen_url` is a string. See
[Templates](./template#rendered-strings-and-typed-values).

A `!set` that is skipped or fails assigns nothing.

### Saving results

`save` stores a task's result under a name.

| Field | Present |
| --- | --- |
| `changed`, `failed`, `skipped` | Always |
| `skip_reason` | When skipped |
| `msg` | When the task reports a message |
| `rc`, `out`, `err` | For a `!shell` command that ran |
| `results` | For a loop or a block |

A skipped task still saves a result, but a skipped `!shell` has no `rc`, `out`
or `err`. [Guard](./condition#skipped-results) anything that reads them.

A loop's `results` is a list in loop order. Each entry is a result with its
`item`. With `with.key`, or when looping over a mapping, `results` is a mapping
from each key to its entry.

### Facts

`!facts` stores what it learns about a host in `gear_facts`. See
[Facts](./fact).

## Names Gear sets

| Name | Value |
| --- | --- |
| `item` | The current element of a loop |
| `gear_facts` | The facts gathered so far |
| `gear_check_mode` | `true` under `--check` |
| `gear_sudo` | The user the task runs as, empty without sudo |
| `gear_delegate_host` | The delegated host, only on delegated tasks |

`!set` and `save` refuse `item` and names starting with `gear_`.

## A worked example

**Runnable input.** Save these three files in a new, empty directory. It runs
on `localhost` and changes nothing.

`inventory.yml`

```yaml
web:
  vars:
    color: group
    retries: 0
  hosts:
    localhost:
      vars:
        color: host
```

`common.yml`

```yaml
color: imported
```

`playbook.yml`

```yaml
- name: Choose values
  groups: [web]
  defaults:
    color: fallback
    region: east
  vars_files: [common.yml]
  vars:
    color: play
  post:
    - !echo
      name: Show the winners
      msg: "color={{ .color }} region={{ .region }} retries={{ .retries }}"
    - !set
      name: Remember the next port
      vars:
        port: "{{ add .retries 8080 }}"

- name: Read them again
  groups: [web]
  post:
    - !echo
      name: Show what survived
      msg: "color={{ .color }} port={{ .port }}"
    - !shell
      name: Look for a marker
      cmd: test -e marker && echo present || echo absent
      report:
        changed: false
      save: marker
    - !echo
      name: Report the marker
      msg: The marker is absent
      with:
        condition: and (not .marker.skipped) (eq (trim .marker.out) "absent")
```

```sh
gear -i inventory.yml -p playbook.yml
```

The first play prints `color=play region=east retries=0`. The second prints
`color=host port=8080`: it has no `vars` or `vars_files`, so the host's value
shows through, while `port` carries over. The last task prints its message.

Add `--extra-vars color=cli` and both plays print `color=cli`. With `--check`
the shell command does not run, so the guard skips the last task.

Next: [Templates](./template).
