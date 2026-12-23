# Your first playbook

This walkthrough uses the example shipped in the repository. It prepares a
small application directory on `localhost`, using synthetic data. It needs no
SSH, sudo or network access, installs no packages and touches no services.

[Install Gear](./) first.

## What the example does

The **inventory** defines a group named `local` that contains `localhost`. It
also selects the environment, `staging`.

<<< ../../../examples/inventory/inventory.yml{yaml}

The **playbook** holds two plays. Both target the `local` group.

<<< ../../../examples/playbook/playbook.yml{yaml}

### Play 1: check readiness

The first play changes nothing. It gathers the hostname and operating system
type, requires Linux, finds the tools the run depends on and measures free
space. The measurement is saved as `free_space` and compared with
`min_free_kb`, which defaults to 10240 KiB. If a check fails, the run stops
before the second play.

The two shell tasks set `report.changed` to `false` because they only read. The
last assertion runs only when the measurement did.

### Play 2: prepare the application environment

The second play runs the `application` **role**, a reusable set of tasks and
handlers kept in `roles/application/` beside the playbook. Its `role.yml` lists
the files to load.

<<< ../../../examples/playbook/roles/application/role.yml{yaml}

The tasks create four directories, keep one configuration file private and
report the outcome.

<<< ../../../examples/playbook/roles/application/tasks/main.yml{yaml}

- The directory task loops over `items`. It reports a change only when the
  command prints `created`.
- The second shell task creates `app/config/staging.conf` if it is missing and keeps its
  mode at `0600`. It notifies `configuration changed` when it changes something.
- The summary reads the saved `config` result to word its message.

The handler subscribes to that notification. It runs only after a change, and
here it only announces the reload that a real service would need.

<<< ../../../examples/playbook/roles/application/handlers/main.yml{yaml}

## Set up a disposable workspace

The playbook writes under the current directory, so run it from a new, empty
one. From the repository root, run

```sh
repo=$PWD
work=$(mktemp -d)
cd "$work"
example() {
  gear -i "$repo/examples/inventory/inventory.yml" \
    -p "$repo/examples/playbook/playbook.yml" "$@"
}
```

`example` is a shell function that saves typing the two input paths. Run the
remaining steps in this same terminal.

## 1. Validate the syntax

```sh
example --syntax-check
```

Gear prints `syntax check passed:` followed by the playbook path.

This step is offline. It loads the inventory, plays and role, but runs no
command and gathers no facts. It cannot tell you whether the run will succeed.

## 2. Preview

```sh
example --check -vv
ls -A
```

Look for the following.

- `localhost: check would_execute` for the configuration file
- `potential notification "configuration changed"`
- `Would reload the staging configuration on` followed by your hostname
- `changed=0` and `potential=1` in the summary
- no output from `ls -A`, because nothing was written

A preview has limits. It skips every shell command, shown as `would_execute`.
It therefore does not know whether the tools exist, how much space is free or
whether the directories are there. It skips the space assertion and leaves the
directories out of the change count.

## 3. Apply

```sh
example -v
stat -c '%a %n' app app/* app/config/*
```

Look for the following.

- `changed=5` in the summary, for four directories and one file
- `Reload the staging configuration on` followed by your hostname
- `Configuration updated`
- `600 app/config/staging.conf` from `stat`

The directory modes follow your `umask`. The playbook does not set them.

## 4. Repeat

```sh
example
```

The summary shows `changed=0`, the message ends with `Configuration unchanged`
and there is no reload. The host already matches the playbook. The shell tasks
still run, but none of them reports a change.

## 5. Introduce drift and preview it

Loosen the file mode by hand.

```sh
chmod 0644 app/config/staging.conf
example --check -vv
stat -c '%a' app/config/staging.conf
```

Gear previews the same commands and potential notification as before.
The command that checks permissions has not run, so the preview cannot
detect the drift. The independent `stat` command still prints `644`.

## 6. Repair

```sh
example -v
stat -c '%a' app/config/staging.conf
example
```

The first run shows `changed`, one reload message and `changed=1`, and
`stat` prints `600`. The last run shows `changed=0` and no reload.

## See a failed check

In a second empty directory, demand more free space than you have.

```sh
mkdir "$work/blocked"
cd "$work/blocked"
example --extra-vars min_free_kb=999999999999
echo "exit status $?"
ls -A
```

The `Require free space` task fails, the run ends with `no live hosts remain`
and the exit status is 1. `ls -A` prints nothing, because the second play never
started.

## Clean up

Everything the example wrote is inside the workspace. Leave it and delete it.

```sh
cd "$repo"
rm -r "$work"
unset -f example
```

Next, try [your first SSH run](./ssh).
