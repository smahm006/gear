# Handlers

A handler is a task that runs only when another task changes something, such as
reloading a service after its configuration changes.

A task sends a **notification** with `and.notify`. A handler answers it with
`with.subscribe`.

## A complete example

**Runnable input.** Save these two files in a new, empty directory. It runs on
`localhost` and writes three empty files there.

`inventory.yml`

```yaml
local:
  hosts: localhost
```

`playbook.yml`

```yaml
- name: Configure the service
  groups: [local]
  handlers:
    - !echo
      name: Reload the service
      msg: Reload requested
      with:
        subscribe: config changed
  post:
    - !shell
      name: Write the configurations
      cmd: |
        umask 077
        if [ ! -e "{{ .item }}" ]; then
          touch -- "{{ .item }}" && echo created
        fi
      report:
        changed: eq .out "created\n"
      with:
        items: [web.conf, worker.conf]
      and:
        notify: config changed
    - !block
      name: Protect the credentials
      tasks:
        - !shell
          name: Create a private token
          cmd: |
            umask 077
            if [ ! -e "token.conf" ]; then
              touch -- "token.conf" && echo created
            fi
          report:
            changed: eq .out "created\n"
          and:
            notify: config changed
      and:
        notify: config changed
    - !echo
      name: Finish
      msg: Done
```

```sh
gear -i inventory.yml -p playbook.yml
```

The first run creates the files.

```text
TASK [Write the configurations]
  localhost: changed
  localhost: changed
TASK [Reload the service]
  localhost: Reload requested
TASK [Protect the credentials]
TASK [Create a private token]
  localhost: changed
TASK [Reload the service]
  localhost: Reload requested
TASK [Reload the service]
  localhost: Reload requested
TASK [Finish]
  localhost: Done
```

The handler ran three times:

1. once for the loop, after both items, although two files changed
2. once for the task inside the block, straight after it
3. once more for the block itself, after its last task

Run it again. Nothing differs, so nothing is notified and the handler is
silent.

```text
TASK [Write the configurations]
  localhost: ok
  localhost: ok
TASK [Protect the credentials]
TASK [Create a private token]
  localhost: ok
TASK [Finish]
  localhost: Done
```

## When a handler runs

A handler runs on the host that notified it, immediately after the notifying
task and before that host's next task. It is not saved up for the end of the
play, and repeated notifications are not merged. To reload once after several
changes, put the tasks in a block and notify from the block only.

A task notifies only if its final result is `changed` and not `failed`.

- A retried task notifies once, after it succeeds.
- A loop notifies once, after its last item. If any item failed, even an ignored
  one, the loop does not notify.
- A block notifies once, after its last task. If any task inside failed, the
  block does not notify. Tasks inside that have their own `notify` have already
  run their handlers.

A handler can read the variable that the notifying task saved. It can have its
own condition, loop, retries or delegation. It needs no tags, so `--tags` never
separates a handler from a selected task.

If a handler fails, the host fails as it would for any task, and later handlers
for that notification do not run. The result saved by the notifying task is
kept. See [Failures](./failure).

## Where to declare them

| Place | Who can notify them |
| --- | --- |
| `handlers` on a play | Every task in the play, including role tasks |
| Files named by a play's `handlers_files` | The same |
| Files named by `handlers` in a role's `role.yml` | That role's tasks only |

A handler file is a plain list of tasks, like a task file. Paths in
`handlers_files` start from the playbook's directory.

**Fragment** of a play:

```yaml
  handlers_files: [handlers/services.yml]
```

Every handler that subscribes to a name runs. A role's handlers run before the
play's, and each list runs in the order declared, with `handlers_files` before
`handlers`.

A handler declared on the play does not see a role's inputs, even when a task
in that role notified it.

## Rules Gear checks

These are checked before any host is contacted.

- Every handler has `with.subscribe`, and only handlers have it.
- A subscription is a literal name, not a template.
- A handler, or a task inside a handler block, cannot use `notify`.
- A literal `notify` matches at least one handler that the task can see.

`notify` may be a template, such as `"restart {{ .service }}"`. It is rendered
for each host when the task has changed something. A name that matches no
handler then fails that host.

To see what a run would notify, [preview it](./preview#notifications).

Next: [Failures](./failure).
