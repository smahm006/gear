# User guide

The guide explains how the parts of a playbook work together.

## The parts of a playbook

A playbook is a list of **plays**. Each play selects inventory groups and runs
**tasks** against their hosts. A task names one module and supplies its
parameters. **Roles** collect tasks so that several playbooks can reuse them.

## Desired state

A task describes how a host should look or what should happen on it. For
managed state such as a file, Gear inspects the host and acts only on what
differs. A shell command has no desired state to inspect, so it runs each time
it is applied.
