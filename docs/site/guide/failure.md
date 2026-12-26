# Failures

## Outcomes

Each task, on each host, ends in one of these states.

| Outcome | Meaning |
| --- | --- |
| `ok` | The host already matched, or the task only reported |
| `changed` | Something was changed or a command ran |
| `failed` | The task did not succeed |
| `skipped` | A condition was false or a loop was empty |

The summary counts them for each host. Its `potential` column belongs to
[previews](./preview#notifications).

## Deciding the outcome

A `!shell` command is `changed` when it exits with status 0 and `failed`
otherwise. `report` replaces either judgement with a
[condition](./condition), which can read `rc`, `out`, `err`, `changed` and
`failed` from the result, as well as variables.

**Fragment** of a task list:

```yaml
- !shell
  name: Look for the account
  cmd: id deploy
  report:
    changed: false
    failed: gt .rc 1
```

Here status 1 means "no such account" and is not a failure. `report` is applied
to each attempt and each loop item, before retries and `and.errors`. It is not
applied to a skipped task.

## Retries

`and.retry` is the number of extra attempts after a failure, so `retry: 5`
allows six attempts in all. `and.delay` is the pause between them in seconds, 1
by default, and needs `retry`.

Each attempt starts again: the condition is checked and the host is inspected
afresh. Only the final result is printed, saved and counted. With `retry` above
zero, a saved result records `attempts`. Blocks cannot retry, so put `retry` on
the tasks inside.

**Runnable input.** Save these two files in a new, empty directory. It runs on
`localhost` and writes one file there. The command fails until its third
attempt.

`inventory.yml`

```yaml
local:
  hosts: localhost
```

`playbook.yml`

```yaml
- name: Wait for readiness
  groups: [local]
  post:
    - !shell
      name: Poll
      cmd: echo . >> polls && test "$(wc -l < polls)" -ge 3
      and:
        retry: 5
        delay: 0
      save: poll
    - !echo
      name: Report
      with: {condition: not .poll.skipped}
      msg: Ready after {{ .poll.attempts }} attempts
```

```sh
gear -i inventory.yml -p playbook.yml
```

It prints `Ready after 3 attempts`. Delete `polls` before running it again, or
the first attempt succeeds.

## What a failure does

`and.errors` applies once the retries are used up.

| `and.errors` | Effect |
| --- | --- |
| `fail` (default) | The host runs no more tasks in this play |
| `ignore` | The host carries on. The result stays `failed` |
| `abort` | Every host stops, and no later play starts |

Under `fail`, other hosts carry on. After an ordinary task failure the host
can participate in the next play that targets it. If every host in a play has failed, the run stops
there.

Make later plays safe for a host that missed earlier work, or use `abort`
where that would be dangerous.

An ignored failure does not notify [handlers](./handlers). Its saved result has
`failed: true`, so a later task can test it.

### Blocks

A failed task stops its block unless the task ignores it. The block then applies
its own `and.errors`, so `ignore` on a block resumes with the task after it.
`abort` from inside a block still stops everything.

**Fragment** of a task list:

```yaml
- !block
  name: Optional warm-up
  and:
    errors: ignore
  tasks:
    - !shell
      name: Fill the cache
      cmd: warm-cache
    - !shell
      name: Check the cache
      cmd: check-cache
```

If filling fails, checking is skipped over and the play continues.

## Errors that cannot be ignored

A module can report a failure while inspecting the host, before any change
runs. Gear skips the requested work and applies `report`, retries and then
`and.errors`, just as for a failed command or assertion. This also applies
during `--check`. Each retry evaluates the task and queries again.

Retries and ignore cannot recover from these errors.

- a connection that cannot be opened or is lost
- a template or condition that cannot be evaluated, such as a missing variable
- a loop source that is missing or has bad keys
- an unknown `delegate_to` host
- a `notify` template that matches no handler

## SSH withdrawal

If setup fails, the transport dies or the peer stops answering
[keepalives](./inventory#ssh-lifetime), Gear closes the connection and excludes
the target for the rest of this invocation. Queued work cannot reconnect.
Gear never replays a command after losing its reply. Check the actual state
before starting a new run, which can connect again.

If `web01` delegates to `builder` and the connection dies, `web01` fails for
this play. `builder` is withdrawn for the run. Another source that needs
`builder` fails without a new dial. Healthy sources can still do unrelated
work in later plays if the playbook continues. A nonzero command exit alone
does not withdraw a target.

## Skipped results

A skipped task is not a failure, and the host carries on. Its saved result has
`skipped: true` and `skip_reason`, and a skipped command has no output.
[Test `skipped`](./condition#skipped-results) before reading it.

## Cancelling a run

Ctrl+C or `SIGTERM` stops the run. Waiting tasks and retry delays end, running
tasks are reported as failed, and nothing is undone. `and.errors: ignore` does
not override cancellation.

Gear tries to stop running commands, but cannot guarantee it. Processes a
command started, and commands run with sudo over SSH, may keep running. Check
the host before repeating a cancelled run.

## Exit status

Gear exits with 1 if any host failed in any play, if the run was aborted or
cancelled, or if the input was invalid. Ignored failures leave it at 0.

Next: [Previewing changes](./preview).
