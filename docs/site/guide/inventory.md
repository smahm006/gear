# Inventory

The inventory is a YAML file that names your hosts and puts them in groups.
Pass it with `-i`.

## Groups and hosts

Every top-level key is a group. Inside a group, `hosts`, `vars` and `env` are
reserved. Any other key is a subgroup.

The `hosts` key takes one host, a list or a mapping.

**Fragment** of an inventory:

```yaml
bastion:
  hosts: bastion.example.com

web:
  hosts:
    - web1.example.com
    - web2.example.com:
        vars:
          gear_ssh_port: 2222

database:
  hosts:
    db1.example.com:
    db2.example.com:
      vars:
        replica: true
```

Use the single form for one host and the list for plain names. Use the mapping
when most hosts carry their own `vars` or `env`. A list may mix both, as `web`
does.

An inventory needs at least one group and at least one host.

## Nested groups

A subgroup's hosts also belong to every group above it.

**Fragment** of an inventory:

```yaml
production:
  vars:
    region: east
    log_level: warn
  frontend:
    hosts: [web1.example.com]
  backend:
    vars:
      log_level: info
    hosts: [app1.example.com]
```

A play that targets `production` runs on both hosts. `app1.example.com` sees
`log_level: info`, because a nearer group overrides its parent, and a host's
own `vars` override every group.

A host may appear in several groups. It is still one host and runs each task
once. Where unrelated groups set the same variable, do not depend on which
wins. Set it on the host instead.

Give each group a different name, wherever it sits in the tree.

## Localhost and SSH

A host named `localhost` runs commands directly on your machine. Every other
name is reached over SSH, including `127.0.0.1`. Set `gear_connection` to
`local` or `ssh` to override either default.

## Connection variables

Set these in `vars` on a host or a group.

| Variable | Purpose | If unset |
| --- | --- | --- |
| `gear_connection` | `local` or `ssh` | `local` for `localhost`, otherwise `ssh` |
| `gear_ssh_hostname` | Address to dial | The inventory name |
| `gear_ssh_port` | SSH port | `--ssh-port`, `GEAR_SSH_PORT`, then `22` |
| `gear_ssh_user` | Login name | `--user`, `GEAR_SSH_USER`, then your own |
| `gear_ssh_private_key` | Unencrypted private key file | `--ssh-key`, then `GEAR_SSH_PRIVATE_KEY` |
| `gear_ssh_password` | Password as a quoted string | None |
| `gear_ssh_timeout` | Total setup time in positive whole seconds | `15` |
| `gear_ssh_host_key_checking` | `false` accepts any host key | Keys are checked |
| `gear_sudo` | User to run tasks as, or `false` | `--sudo` |

Inventory values override the SSH user, port and private key options.
The `--insecure-host-keys` flag disables verification for every host, even
when the inventory sets `gear_ssh_host_key_checking` to `true`.
Play variables and `--extra-vars` do not change how Gear connects.

Gear picks one way to log in. A private key file is used if one is configured.
Otherwise Gear tries the agent socket from `--ssh-agent-socket` or
`SSH_AUTH_SOCK`. It selects password authentication only if it has no key
file and cannot connect to an agent. See [SSH authentication](../reference/cli#ssh-authentication).

::: warning
Turning off host key checking removes your protection against a machine
posing as the host. Keep passwords out of inventories you commit.
:::

## SSH lifetime

Set `gear_ssh_timeout: 60` in the target's inventory `vars` if login needs
more time. DNS, TCP setup, handshake and authentication, including agent
interaction, share one budget. An earlier cancellation still takes effect.

After login Gear checks the SSH peer every 15 seconds, even when idle.
A reply declining the request counts as a response. Three missed intervals
(about 45 seconds waiting for a reply) cause [withdrawal](./failure#ssh-withdrawal).
These intervals are fixed.

Commands have **no time limit**. A quiet migration or a hung process can run
indefinitely while the server responds. Interrupt the run to cancel it.

## Environment

`env` sets environment variables for the commands Gear runs on a host.

**Fragment** of an inventory:

```yaml
web:
  env:
    LANG: C.UTF-8
  hosts:
    web1.example.com:
      env:
        APP_HOME: /srv/app
```

A host's own entry wins over a group's, and a nearer group wins over its
parent. These are process variables, such as `$APP_HOME` in a shell command.
They are not playbook variables.

## Host requirements

Gear installs nothing on a host. Each one needs:

- Linux with a shell and the standard utilities
- for SSH hosts, a login that already works and a known host key
- for tasks that use sudo, permission to run it without a password prompt

Gear does not read `~/.ssh/config`. Put addresses, ports and users in the
inventory. [Your first SSH run](../getting-started/ssh) shows the setup.

Next: [Playbooks](./playbook).
