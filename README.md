# Gear

Gear runs YAML playbooks on Linux machines locally or over SSH. Use one
playbook to run commands across an inventory and report the outcome on
each host.

Gear is built on four ideas.

- **Agentless.** A single static binary runs on your machine and talks to the
  rest over SSH. Nothing is installed on the hosts you manage.
- **Simple.** Playbooks are YAML, and the hosts you already reach over SSH
  need nothing more than a shell and the standard Linux utilities.
- **Reusable.** Tasks group into roles that other playbooks call with
  different variables, so one definition serves many machines.
- **Previewable.** Use `--check` to inspect commands before running them.
  Shell tasks run on every apply. Write the command to check the current
  state and tell Gear which output means something changed.

## Build and install

### Build from source

Install Go 1.27 or later and GNU Make. From the repository root, run

```sh
make build
./bin/gear --version
```

### Install for your user

Copy the binary to your local executable directory.

```sh
mkdir -p "$HOME/.local/bin"
install -m 755 bin/gear "$HOME/.local/bin/gear"
```

If that directory is missing from your `PATH`, add the following line to
your shell profile and open a new terminal.

```sh
export PATH="$HOME/.local/bin:$PATH"
```

## Documentation

- [Getting started](https://smahm006.github.io/gear/getting-started/) - install
  Gear and run a playbook locally or over SSH.
- [User guide](https://smahm006.github.io/gear/guide/) - how the parts of a
  playbook work together.
- [Modules](https://smahm006.github.io/gear/modules/) - what each module
  accepts, changes and returns.
- [Reference](https://smahm006.github.io/gear/reference/) - exact syntax,
  types, defaults and precedence.

## License

Gear is inspired by [JetPorch](https://github.com/jhawkesworth/jetporch_docs) and distributed under the [Apache License 2.0](LICENSE).

Copyright (c) 2026 Sohaib Mahmood
