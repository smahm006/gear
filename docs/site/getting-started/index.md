# Getting started

Gear runs on your machine and manages Linux hosts, either directly on
`localhost` or over SSH. Nothing is installed on the hosts you manage.

## What you need

- **To build Gear:** Go 1.27 or later and GNU Make.
- **On each managed host:** a shell and the standard Linux utilities.
- **For remote hosts:** SSH access that already works for your user.

## How a run fits together

An **inventory** names your hosts and arranges them into groups. A **playbook**
selects groups and lists the tasks to apply to them. Preview a run with
`--check` before letting it change anything.
