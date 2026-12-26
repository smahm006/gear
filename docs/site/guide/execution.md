# Execution

This page explains when each task runs, on which hosts and on which machine.

## What a play runs

A play runs on the hosts of its `groups`, narrowed by
[`--limit`](./playbook#choosing-hosts). A host that belongs to several of those
groups takes part once. It works through the `pre` tasks, each role and then
the `post` tasks. Plays run one after another.

## Lockstep and independent order

The execution order decides whether hosts wait for each other.

| Order | Behaviour |
| --- | --- |
| `task` (default) | Every host finishes a task before any host starts the next |
| `host` | Each host runs through the play at its own pace |

Set it with `execution_order` on a play. `--execution-order` overrides every
play.

**Runnable input.** Save these two files in a new, empty directory. Two names
for your own machine stand in for two hosts, one of them slow.

`inventory.yml`

```yaml
fleet:
  vars:
    gear_connection: local
  hosts:
    alpha:
      vars:
        pause: "1"
    bravo:
      vars:
        pause: "0"
```

`playbook.yml`

```yaml
- name: Watch the order
  groups: [fleet]
  post:
    - !shell
      name: Prepare
      cmd: sleep {{ .pause }}
    - !echo
      name: Finish
      msg: done
```

```sh
gear -i inventory.yml -p playbook.yml
gear -i inventory.yml -p playbook.yml --execution-order host
```

In `task` order, `bravo` waits for `alpha` before either host finishes.

```text
TASK [Prepare]
  bravo: changed
  alpha: changed
TASK [Finish]
  bravo: done
  alpha: done
```

In `host` order, `bravo` finishes first. A line that arrives under a later
banner names its task.

```text
TASK [Prepare]
  bravo: changed
TASK [Finish]
  bravo: done
  alpha [Prepare]: changed
  alpha: done
```

Within a task, results appear as hosts finish, so their order can vary.

A [handler](./handlers) runs on a host straight after the task that notified
it. In `task` order, other hosts wait for the handler too before they start the
next task.

## Forks

`--forks` limits how many task attempts run at once across all hosts. The
default is 20. A host waiting between retries, or for a
[shared target](#shared-targets), does not use a fork. With
`--forks 1`, hosts start each task in order of their names, though a host that
is waiting to retry lets the next one start.

## Loops

`with.items` repeats a task. It takes a list, a mapping or the name of a
variable that holds either, such as `disks` or `app.disks`. Each host reads the
items once, when it reaches the task, so hosts can loop over different values.

A host runs its items one at a time, in order. A list keeps its order. A
mapping is taken in key order, and `.item.key` and `.item.value` name the two
halves of each entry. The condition is checked for every item, and each item
gets its own retries.

In `task` order the whole loop is one task: hosts wait for each other after the
last item, not between items.

A failure that is not ignored stops the loop at that item. An empty loop is
reported as skipped.

### Ordered and keyed results

`save` on a loop stores one entry per item under `results`, each with its
`item`. The shape depends on the input.

| Input | `results` is | Read an entry with |
| --- | --- | --- |
| A list | A list, in loop order | `(index .probe.results 0).out` |
| A list with `with.key` | A mapping by that field | `.probe.results.web.out` |
| A mapping | A mapping by its keys | `.probe.results.web.out` |

`with.key` names a field of each item, or `item` to use the item itself. A
missing or repeated key is an error. `with.key` is not allowed on a mapping,
which already has keys. A name that is not a plain word needs
`(index .probe.results "web-1")`.

**Fragment** of a task list:

```yaml
- !shell
  name: Read each size
  cmd: du -s {{ .item.path }}
  report:
    changed: false
  with:
    items:
      - { name: logs, path: /var/log }
      - { name: cache, path: /var/cache }
    key: name
  save: size
- !echo
  name: Show the log size
  msg: "{{ .size.results.logs.out }}"
```

The loop's own `changed` and `failed` are true if any item's are. It is
`skipped` only if every item was.

## Blocks

A [block](./task#blocks) runs its tasks in order. Its condition is checked once
for each host, before the first task, or once for each item if the block loops.
If it is false, nothing inside runs. A task that fails without being ignored
stops the rest of the block.

In `task` order, hosts wait for each other after every task in a block. A
looped block is different: each host runs through all its iterations before any
host moves on.

`save` on a block stores `results` keyed by the `save` names of its direct
tasks, so those names must differ.

## Delegation

`with.delegate_to` runs a task on another host. It takes an inventory host
name, may be a template and can be set on a block.

**Fragment** of a task list:

```yaml
- !shell
  name: Take this host out of the load balancer
  cmd: drain-backend {{ .backend_name }}
  with:
    delegate_to: "{{ .balancer }}"
```

Only the connection moves. The task still belongs to the original host.

| Taken from the original host | Taken from the delegated host |
| --- | --- |
| Variables and facts in templates and conditions | Connection settings |
| Saved results | Environment from `env` |
| Failures, which drop the original host | `gear_sudo` from the inventory |

`gear_delegate_host` holds the delegated name while the task runs. A name that
is not in the inventory fails the host, except `localhost`, which is always
available. [`!facts`](./fact#gathering) reads the delegated host and stores the
result for the original one.

The delegate supplies `gear_ssh_timeout`. If its SSH connection dies,
[withdrawal](./failure#ssh-withdrawal) follows the delegate across plays.
The source keeps the failed task result.

A handler does not inherit the delegation of the task that notified it.

### Local delegation

Delegating to `localhost`, or to any host with a local connection, runs the task
on the machine where Gear runs.

::: warning
Local delegation is unrestricted and needs no opt-in. A templated
`delegate_to` or command built from values a remote host supplied can therefore
run on your machine. Treat those values as untrusted.
:::

It has these limits.

- Commands run as the user running Gear unless sudo applies.
- Relative paths start from Gear's current directory, not the playbook's.
- Nothing is copied between the two machines. Templates can carry values across,
  but files stay where they are.
- Sudo from the task, block, play or `--sudo` follows the task to your machine.
  Set `sudo: false` if you do not want that.

## Shared targets

Gear never runs two task attempts on the same inventory host at once. If ten
web servers delegate to one balancer, their attempts take turns.

This covers one attempt, not a sequence. Another host can run between two tasks
of yours, so put steps that must not be interleaved in one command. Two
inventory names for the same machine count as two hosts.

## Sudo

The first of these that is set decides the user.

1. `with.sudo` on the task
2. `with.sudo` on the nearest enclosing block
3. `sudo` on the play
4. `gear_sudo` in the inventory, for the host the task runs on
5. `--sudo`

A username runs the task as that user. `false` turns sudo off, and `true` is
rejected. Under
delegation, step 4 reads the delegated host.

Next: [Handlers](./handlers).
