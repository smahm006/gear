# Application server

The [playbook](playbook/playbook.yml) prepares a disposable application
environment on [localhost](inventory/inventory.yml). It needs no SSH, sudo or
network access. The first play checks that the host is ready. The second
creates `app/` and keeps `app/config/staging.conf` private. The
[online walkthrough](https://smahm006.github.io/gear/getting-started/local)
explains each step.

## Try it on Debian

You need Go 1.27 or later, GNU Make and Git. From the repository root, build
Gear. The playbook writes under the current directory, so run it from a fresh
one.

```sh
make build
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
