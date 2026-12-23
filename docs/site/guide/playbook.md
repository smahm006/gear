# Playbooks

A playbook is a YAML list of plays. Pass it with `-p`. Plays run from top to
bottom.

**Fragment** of a playbook, which needs a matching inventory and a `deploy`
role:

```yaml
- name: Configure the web servers
  groups: [frontend]
  pre:
    - !shell
      name: Record the start
      cmd: date >> deploy.log
  roles:
    - role: deploy
      vars:
        release: "2.4"
      tags: [app]
  post:
    - !echo
      name: Finish
      msg: Deployment finished
```

## Choosing hosts

`groups` is required and names one or more inventory groups, at any depth. The
play runs on the hosts of all of them. The special name `all` selects every
host. A group that does not exist stops the run before any host is contacted.

`--limit` narrows a run without editing the playbook. It accepts host names and
group names, combined with `AND`, `OR`, `NOT` and parentheses.

```sh
gear -i inventory.yml -p playbook.yml --limit "frontend AND NOT web1.example.com"
```

The limit can only remove hosts from a play. A group name selects those of its
hosts that the play already targets, so it can be a subgroup, a parent or any
other group in the inventory. A play left with no hosts stops the run.

## Order within a play

1. `pre` tasks
2. each role in `roles`, in the order listed
3. `post` tasks

All three are optional. A role's entry takes `role`, `vars` and `tags`. See
[Roles](./role).

Hosts work through the tasks together: by default every host finishes a task
before any host starts the next.
[Execution](./execution) explains the alternative.

## Where paths resolve

| Path | Resolved from |
| --- | --- |
| `-i` and `-p` | Your current directory |
| `vars_files` and `handlers_files` | The playbook's directory |
| `role: name` | `--roles` or `GEAR_ROLES_PATH`, then `roles/` beside the playbook |
| A role's `tasks` and `handlers` | Its own `tasks/` and `handlers/` directories |
| `!shell` commands, local | Your current directory |
| `!shell` commands, over SSH | The login user's home directory |

The last two rows mean a relative path in a task never refers to the
playbook's directory. Use absolute paths when the location matters.

## Importing files

Two play keys read other files.

**Fragment** of a play:

```yaml
  vars_files: [vars/common.yml]
  handlers_files: [handlers/services.yml]
```

`vars_files` lists mappings of variables. `handlers_files` lists task files
whose tasks run when notified. Both take literal paths relative to the
playbook's directory, without templates. There is no key that imports a task
list into a play. Use a role for that.

## Check before running

```sh
gear -i inventory.yml -p playbook.yml --syntax-check
```

This loads the inventory, playbook, imported files and roles, without
contacting any host. Unknown keys are errors, so a misspelled setting does not
pass silently.

Next: [Tasks](./task).
