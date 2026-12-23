# Roles

A role is a directory of tasks and handlers that plays can share. Move tasks
into one when a second play or playbook needs them.

## Layout

```text
playbook.yml
roles/
  marker/
    role.yml
    tasks/
      main.yml
    handlers/
      main.yml
```

The directory name is the role's name. `role.yml` is required, and only the
files it lists are loaded.

| `role.yml` key | Purpose |
| --- | --- |
| `name` | Description of the role |
| `tasks` | Files in `tasks/`, run in this order |
| `handlers` | Files in `handlers/` |
| `defaults` | Fallback values for variables |
| `vars` | Role values that override `defaults` |
| `tags` | Selection tags for every task in the role |

A task or handler file is a plain list of tasks. A role's handlers are visible
only to that role's tasks.

## Role inputs

A play passes inputs with `vars` and labels the invocation with `tags`. It may
list the same role more than once with different inputs.

Role inputs are defaults, not overrides. From weakest to strongest:

1. the play's `defaults`
2. the role's `defaults`
3. the role's `vars`
4. the `vars` in the play's `roles` entry
5. inventory variables, play variables and `--extra-vars`

So if the inventory sets `marker_name`, it wins over the value in the `roles`
entry. Give role inputs names specific to the role, such as `marker_name`
rather than `name`, to avoid accidental overrides.

## A complete example

**Runnable input.** Save these five files in a new, empty directory, keeping
the paths. It runs on `localhost` and writes two empty files there.

`inventory.yml`

```yaml
local:
  hosts: localhost
```

`playbook.yml`

```yaml
- name: Create markers
  groups: [local]
  roles:
    - role: marker
    - role: marker
      vars:
        marker_name: second
      tags: [extra]
```

`roles/marker/role.yml`

```yaml
tasks: [main.yml]
handlers: [main.yml]
defaults:
  marker_name: first
```

`roles/marker/tasks/main.yml`

```yaml
- !shell
  name: Create the marker
  cmd: |
    umask 077
    if [ ! -e "{{ .marker_name }}.marker" ]; then
      touch -- "{{ .marker_name }}.marker" && echo created
    fi
  report:
    changed: eq .out "created\n"
  and:
    notify: marker changed
```

`roles/marker/handlers/main.yml`

```yaml
- !echo
  name: Report the change
  msg: "Updated {{ .marker_name }}.marker"
  with:
    subscribe: marker changed
```

Check it, then run it.

```sh
gear -i inventory.yml -p playbook.yml --syntax-check
gear -i inventory.yml -p playbook.yml
```

The run creates `first.marker` and `second.marker`, and each handler reports
its file. A second run changes nothing and reports nothing. Add `--tags extra`
to run only the second invocation.

For a larger role, see [your first playbook](../getting-started/local).

Next: [Variables](./variable).
