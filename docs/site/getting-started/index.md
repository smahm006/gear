# Getting started

Gear runs on your machine and manages Linux hosts, either directly on
`localhost` or over SSH. Nothing is installed on the hosts you manage.

This page installs Gear. Two walkthroughs follow it.

1. [Your first playbook](./local) prepares a disposable application directory
   on your own machine. It needs no SSH, sudo or network access.
2. [Your first SSH run](./ssh) applies a small playbook to a disposable remote
   host.

## What you need

**To build Gear**

- Go 1.27 or later
- GNU Make
- Git

**On each managed host**

- Linux with a shell and the standard utilities

**For remote hosts**, you also need an SSH login that already works.

The walkthroughs assume Debian, which is the only distribution covered by
Gear's remote test suites.

## Build and install

Clone the repository and build the binary.

```sh
git clone https://github.com/smahm006/gear.git
cd gear
make build
```

Copy it to your local executable directory.

```sh
mkdir -p "$HOME/.local/bin"
install -m 755 bin/gear "$HOME/.local/bin/gear"
export PATH="$HOME/.local/bin:$PATH"
```

The `export` line lasts for the current terminal. If the directory is not
already on your `PATH`, add the line to your shell profile as well.

## Verify the version

```sh
command -v gear
gear --version
```

The first command prints the path of the copy you installed. The second prints
one line of this form, with your own version, commit and build time.

```text
Gear version <version>, build <commit>, date <time>
```

Stay in the repository directory and continue with
[your first playbook](./local).

## Uninstall

Remove the binary. Your inventories and playbooks stay where they are.

```sh
rm "$HOME/.local/bin/gear"
```
