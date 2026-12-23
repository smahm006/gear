# Application server

The [playbook](playbook/playbook.yml) prepares a disposable application
environment on [localhost](inventory/inventory.yml). It needs no SSH, sudo or
network access.

1. **Check readiness.** Gather the hostname and OS type, require Linux, find
   the tools and compare free space with `min_free_kb` (default 10240).
2. **Prepare the environment.** The
   [application role](playbook/roles/application/tasks/main.yml) creates
   `app/` with `config/`, `data/` and `logs/`, then keeps
   `config/staging.conf` at mode `0600`. The inventory selects `staging`. A
   [handler](playbook/roles/application/handlers/main.yml) announces a reload
   when the file changes.

[Run the example](#try-it-on-debian) · [Modes](#choose-a-mode) ·
[Results](#read-a-saved-result) · [Variables](#variables-and-discovery) ·
[Handlers and retries](#order-failures-and-handlers) ·
[Delegation](#connections-and-privileges) · [Migration](#migrate-from-m0)

## Try it on Debian

Build Gear with `make build` from the repository root. The playbook writes
under the current directory, so run it from a fresh one.

```sh
repo=$PWD
work=$(mktemp -d)
cd "$work"
set -- -i "$repo/examples/inventory/inventory.yml" -p "$repo/examples/playbook/playbook.yml"
"$repo/bin/gear" "$@" --syntax-check
"$repo/bin/gear" "$@" --check -vv
ls -A
"$repo/bin/gear" "$@" -v
stat -c '%a %n' app app/* app/config/*
"$repo/bin/gear" "$@"
```

| Step | What to expect |
| --- | --- |
| Preview | `changed=0`, a potential notification and `Would reload`. `ls -A` prints nothing. |
| Apply | `changed=5` (four directories and the file), one reload message and `Configuration updated`. The file reads `600`. |
| Repeat | `changed=0`, `Configuration unchanged` and no reload message. |

Preview skips shell commands. It cannot tell whether the directories exist,
whether the tools are present or how much space is free, so it skips the
space assertion and does not count directory changes.

Introduce permission drift, preview it and repair it.

```sh
chmod 0644 app/config/staging.conf
"$repo/bin/gear" "$@" --check -vv
stat -c '%a' app/config/staging.conf
"$repo/bin/gear" "$@" -v
stat -c '%a' app/config/staging.conf
"$repo/bin/gear" "$@"
```

The preview skips the permission check and leaves `644`. The repair restores `600` and
announces one reload. The last run is silent about reloading.

To see a failed prerequisite stop the run, demand more space than you have
in a second empty directory. The second play never starts.

```sh
mkdir "$work/blocked"
cd "$work/blocked"
"$repo/bin/gear" "$@" --extra-vars min_free_kb=999999999999
ls -A
```

Gear exits with status 1 and `ls -A` prints nothing. Clean up afterwards.

```sh
cd "$repo"
rm -r "$work"
```

Debian is the only distribution covered by the remote test suites.

## Choose a mode

| Mode | What Gear does | What you can learn |
| --- | --- | --- |
| `--syntax-check` | Loads inventory, plays, roles, imports and filtered tasks offline. No credentials, discovery, commands or event log. | Checks schemas, groups, selectors, expressions, static subscriptions and literal loop keys. Runtime values, dynamic names and reachability remain unverified. |
| `--check` | Gathers requested facts, runs local controls and simulates notifications. Skips shell execution and managed writes. | Shows which commands would run. Assertions and explicit failures can still stop the run. |
| Apply (no mode flag) | Queries, performs required actions and runs eligible commands and handlers. | Reports actual outcomes. Repeat to check convergence. |

Both inputs are required. Use the two check flags separately.
`gear_check_mode` is true during preview and false during apply.

`!echo` appears by default. Add `-v` for commands and `!debug`, `-vv` for
query verdicts and differences, and `-vvv` for command output. Bare
`!debug` inspects all effective variables. Use `vars` for selected paths
or `msg` for a message. Hidden debug tasks still evaluate.
In JSONL, read `task_check_status.verdict` as the query verdict and
`predicted_change` as the reported prediction when present. A
`notification_preview` with `potential: true` depends on a command
that did not run. A known false change report rules that notification out.

**Gear does not redact credentials.** Rendered commands, diagnostics,
saved results, debug output and JSONL can expose them even at low verbosity.
Use synthetic data and protect logs.

## Read a saved result

`save` stores a snapshot on the original host. Inspect the first loop item
with `.log_files.results.deploy`.

Every result has boolean `changed`, `failed` and `skipped`. Optional fields
include a list of differing names in `changes`, a diagnostic string `msg`
and an integer `attempts`. Module fields sit alongside them. An executed
shell returns integer `rc` and strings `out` and `err`. A preview has none
of these. Guard consumers before rendering, as the first play does for its
free space assertion.

```yaml
- !echo
  msg: "{{ .free_space.out }}"
  with:
    condition: not .free_space.skipped
```

A skip replaces any previous save. Its reason is `condition`, `check_mode`
or `empty_items`. Reading unavailable output fails. A tag filter removes
the task entirely, so it produces no save.

| Source | Binding | Saved `results` |
| --- | --- | --- |
| List | `.item` or `.item.name` | Ordered list, including duplicates. Use `(index .logs_result.results 0).item` for the first item. |
| List with `key: item` or a field such as `key: name` | Original item | Mapping by unique scalar key |
| Dictionary | `.item.key` and `.item.value` | Mapping by original key, visited in lexical order |
| `!block` | Child tasks | Mapping by direct child save name. Each save also remains available on the host. |

Loops snapshot the collection once per host at task entry. Each entry
includes its item and result. Empty loops save an empty list or mapping.
A loop over a block nests each block's child mapping under its item.
All executed children contribute to status, including unsaved children.

## Variables and discovery

From strongest to weakest, Gear uses the following sources.

1. Repeated `--extra-vars key=value` arguments supply run-wide strings.
   The last value for a key wins.
2. `!set` and `save` replace whole values on one host through subsequent
   plays. A new invocation starts fresh.
3. Inline play `vars` override `vars_files`. Later files win over earlier
   ones. Both sources expire at the end of the play.
4. Inventory host variables, then group variables, nearest group first.
   Inventory `env` supplies command environment strings separately.
5. Role invocation `vars`, role definition `vars`, then role defaults,
   all local to the invocation.
6. Play defaults apply only to the current play.

Declarative mappings merge recursively. Lists, scalars, explicit null and
different types replace weaker values. Imported paths are literal and
relative to the playbook. Declarative values stay literal. A single
expression in `!set` retains its type, while surrounding text yields a
string. All assignments in one task read the same snapshot and commit
together. Names beginning with `gear_` and the loop binding `item` are
reserved. Use `defined "x"` to test presence, including explicit null.

Discovery is explicit. Bare `!facts` gathers all supported fields.
`gather: hostname` or `gather: [hostname, arch]` refreshes only the named
fields under `gear_facts`. Other fields survive across plays. Release
components are strings or null when unavailable.

| Helper | Conversion and limits |
| --- | --- |
| `int` | Accepts integers, finite floats truncated toward zero, or decimal strings with optional surrounding whitespace. The result must fit a signed 64-bit integer. |
| `float` | Accepts numbers or numeric strings with optional surrounding whitespace. The result must be finite and fit a 64-bit float. |
| `bool` | Accepts booleans and the exact strings `true` and `false`. |
| `string` | Accepts strings, booleans and finite numbers within the supported ranges. |

Arithmetic requires numbers. Integer division truncates toward zero and
`mod` takes integers only. A float operand promotes arithmetic to floating
point. Overflow, non-finite results and zero divisors are errors. `ceil`,
`floor` and `round` return signed 64-bit integers. Halfway values round away
from zero, so `round -2.5` gives `-3`.

## Order, failures and handlers

`--execution-order host` lets each host advance independently. An explicit
CLI value overrides each play's `execution_order`. The default, `task`,
waits for all surviving hosts at each task and each child of a plain
block. A loop, including one over a block, shares a single barrier. Both
orders wait at play boundaries. `--forks` defaults to 20 active attempts.
Retry delays and waits for a shared target leave capacity free.

A successful shell command counts as changed by default. A nonzero exit
fails. Use `report.changed` and `report.failed` to override those outcomes
with booleans or expressions against the same raw attempt. Reporting cannot
authorize a write or hide a connection or template error.

For example, add this task to a play's `pre` list to wait for a file on
the target. Only use it when another process supplies the file.

```yaml
- !shell
  name: Wait for deployment readiness
  cmd: test -f ready
  report:
    changed: false
  and:
    retry: 5
    delay: 2
    errors: abort
  save: readiness
```

Five retries allow six attempts per host and item. Gear queries again
after each delay, stops on success and saves only the final outcome with
its attempt count. Delay defaults to one second and requires a retry
count. Retry individual children of a block.

Use `!fail` for an explicit failure or `!assert` to check one condition
with `that` or a list with `all`, `any` or `none`. Both obey the same
error policy as commands.

After retries, `and.errors` defaults to `fail`, which drops the host for
the play. Losing all hosts stops the book. `abort` cancels the whole run.
`ignore` keeps the failure visible and lets execution continue. Gear exits
with status 1 for any unhandled host failure, even if other hosts finish.
Ignored failures alone do not cause a nonzero exit.

Use `and.notify` on a trigger and a literal `with.subscribe` on each
handler. A successful change delivers once per matching subscriber on
the original host, immediately after saving and before the next task.
A later change can trigger the same handler again. A loop or block can
notify once for the aggregate. Child notifications still run immediately.
Ignored failures never notify. Handlers cannot notify other handlers.

Private handlers see only their role invocation and run first, in
declaration order. List their filenames in `role.yml` under `handlers`,
relative to the role's `handlers/` directory. Play handlers see pre,
roles and post. Playbook-relative `handlers_files` load in order before
inline `handlers`. Unknown literal notifications fail loading. Templated
names must match when delivered.

## Connections and privileges

Connection defaults come from CLI flags, then environment, then built-in
defaults. Host settings such as `gear_ssh_user`, `gear_ssh_port` and
`gear_ssh_private_key` override the corresponding defaults. Use
`--known-hosts` to select a trusted host key file.

**Local delegation is unrestricted.** A literal or templated
`with.delegate_to` can run commands on the controller through `localhost`
or a local alias without an opt-in. Treat remote values used in targets
and shell commands as untrusted. The target supplies the connection.
The original host retains variables, results, failures and notifications.
`gear_delegate_host` identifies the delegate.

Passwordless sudo uses the first explicit setting from task `with.sudo`,
enclosing blocks from nearest outward, play `sudo`, target inventory
`gear_sudo`, then `--sudo USER`. Supply a username or YAML `false` to
cancel inherited escalation. Boolean `true` is invalid.

## Migrate from M0

| Previous form or behaviour | Current form or behaviour |
| --- | --- |
| `--strategy lockstep` or `--strategy independent` | `--execution-order task` or `--execution-order host` |
| Shell `changed_when` and `failed_when` | Task `report.changed` and `report.failed` |
| `and.ignore_errors: true` or `false` | `and.errors: ignore` or `fail` (the default) |
| `isdefined "x"` | `defined "x"` |
| Shell `save` | Keep `save` and existing output paths. All tasks can now save typed results. |
| Runtime values lost at each play | Values persist by inventory hostname for one playbook run. Rename reused saves if necessary. |
| Loops expanded before execution | Each host resolves items at task entry. Empty collections skip. |

Run `--syntax-check` after migrating. Gear rejects retired spellings,
unknown keys, extra YAML documents and invalid tasks even when filtered
out. Preview next to catch missing runtime values and unguarded reads.
