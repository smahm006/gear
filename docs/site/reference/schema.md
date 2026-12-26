# File schema

All files are YAML with one document each. Unknown keys are errors. Paths
written inside a playbook are relative to the playbook's directory.

## Inventory

The top level is a mapping from group names to groups. At least one group and
one host are required.

| Group key | Type | Meaning |
| --- | --- | --- |
| `hosts` | Name, list or mapping | Hosts of the group |
| `vars` | Mapping | Variables for those hosts |
| `env` | Mapping | Environment variables for their commands |
| Any other key | Group | A nested group of that name |

A list may mix names with one-host mappings. A host takes only `vars` and
`env`, or nothing.

**Fragment** of an inventory:

```yaml
production:
  env:
    LANG: C.UTF-8
  web:
    vars:
      gear_ssh_user: deploy
    hosts:
      - web1
      - web2:
          vars:
            gear_ssh_hostname: 192.0.2.12
local:
  hosts: localhost
```

A parent group contains the hosts of its subgroups. For both `vars` and `env`,
a host's own value beats its nearest group, which beats that group's parents.
See [Inventory](../guide/inventory).

### Connection keys

Set these in the `vars` of a host or group. Gear reads connection settings from
the inventory only. Play variables and `--extra-vars` do not change them.

| Key | Type | Default |
| --- | --- | --- |
| `gear_connection` | `ssh` or `local` | `local` for a host named `localhost`, else `ssh` |
| `gear_ssh_hostname` | String | The host's name |
| `gear_ssh_port` | Integer | [`--ssh-port`](./cli#options) |
| `gear_ssh_user` | String | [`--user`](./cli#options) |
| `gear_ssh_private_key` | Path | [`--ssh-key`](./cli#options) |
| `gear_ssh_password` | Quoted string for [masking](../guide/template#shell-commands-and-secrets) | None |
| `gear_ssh_timeout` | Positive integer seconds, within the timer range | `15` |
| `gear_ssh_host_key_checking` | Boolean | `true` unless [`--insecure-host-keys`](./cli#environment-variables-and-precedence) is set |
| `gear_sudo` | User name or `false` | [`--sudo`](./cli#environment-variables-and-precedence) |

## Playbook

A playbook is a list of at least one play, run in order.

| Play key | Type | Default | Meaning |
| --- | --- | --- | --- |
| `name` | String | Empty | Label |
| `groups` | List of group names | Required | Hosts to run on. `all` means every group |
| `vars` | Mapping | None | [Play variables](./variables) |
| `defaults` | Mapping | None | Fallback values |
| `vars_files` | List of paths | None | Variable files, later ones win |
| `sudo` | User name or `false` | Inherited | Sudo for the play |
| `execution_order` | `task` or `host` | `task` | Order of work |
| `pre` | [Task list](#tasks) | None | Run before roles |
| `roles` | List of role entries | None | Run in order |
| `post` | Task list | None | Run after roles |
| `handlers` | Task list | None | Inline handlers |
| `handlers_files` | List of paths | None | Task files of handlers, ordered before `handlers` |

`vars_files` and `handlers_files` take literal relative paths, without
templates. Each variable file must contain a mapping.

### Role entries

| Key | Type | Meaning |
| --- | --- | --- |
| `role` | String | Name of the role directory |
| `vars` | Mapping | Inputs for this invocation |
| `tags` | List | Selection tags for all its tasks |

## Roles

A role is a directory holding `role.yml`, with task files under `tasks/` and
handler files under `handlers/`.

| `role.yml` key | Type | Meaning |
| --- | --- | --- |
| `name` | String | Description. Output uses the directory name |
| `defaults` | Mapping | Weakest values of the role |
| `vars` | Mapping | Values that override `defaults` |
| `tags` | List | Selection tags for all its tasks |
| `tasks` | List of file names | Files under `tasks/`, run in order |
| `handlers` | List of file names | Files under `handlers/`, private to the role |

Each task or handler file is a task list. See [Roles](../guide/role).

### Role search path

Gear takes the first directory that contains `NAME/role.yml`, looking in:

1. Each `--roles` directory, or those of `GEAR_ROLES_PATH` when no flag is
   given.
2. `roles/` beside the playbook.

## Tasks

A task is a mapping with a module tag. A tag alone, such as `- !facts`, is a
task with no parameters.

| Task key | Type | Meaning |
| --- | --- | --- |
| `name` | String | Label |
| `with` | Mapping | [When and how to run](./modifiers#with) |
| `and` | Mapping | [Failure and notification](./modifiers#and) |
| `output` | Mapping | [Capture and sensitivity](./modifiers#output) |
| `save` | Variable name | [Store the result](./modifiers#save) |
| `report` | Mapping | [Override the outcome](./modifiers#report) |
| Other keys | | Parameters of the module |

The module tags are [`!shell`](../modules/shell),
[`!set`](../modules/set), [`!facts`](../modules/facts),
[`!echo`](../modules/echo), [`!debug`](../modules/debug),
[`!fail`](../modules/fail) and [`!assert`](../modules/assert).

## Blocks

`!block` takes `tasks`, a non-empty task list that may contain blocks, along
with the task keys above. `and.retry` and `and.delay` are not allowed on it.

## Handlers

A handler is a task or block with `with.subscribe`, a literal name. Only
handlers may set it, and handlers cannot use `and.notify`. See
[Handlers](../guide/handlers).
