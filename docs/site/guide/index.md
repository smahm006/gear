# User guide

The guide explains how the parts of a playbook work together.

## The parts of a playbook

A playbook is a list of **plays**. Each play selects inventory groups and runs
**tasks** against their hosts. A task names one module and supplies its
parameters. **Roles** collect tasks so that several playbooks can reuse them.

## Desired state

A shell command runs each time you apply the playbook. To make a task
repeatable, check the current state in the command and change only what
differs. Use `report.changed` to tell Gear how to interpret the result.

## Reading order

1. [Inventory](./inventory) - name your hosts, group them and say how to reach
   them.
2. [Playbooks](./playbook) - choose hosts and order the work.
3. [Tasks](./task) - add conditions, loops, tags and failure settings.
4. [Roles](./role) - move repeated tasks somewhere they can be reused.
5. [Variables](./variable) - know which value each host sees.
6. [Templates](./template) - put values into task parameters.
7. [Conditions](./condition) - decide whether a task runs.
8. [Facts](./fact) - learn about a host before acting on it.
9. [Execution](./execution) - know when and where each task runs.
10. [Handlers](./handlers) - react to changes.
11. [Failures](./failure) - decide what happens when something goes wrong.
12. [Previewing changes](./preview) - see what a run would do.

Blocks marked **Fragment** show part of a file. A set marked **Runnable input**
is complete and can be saved and run as shown.
