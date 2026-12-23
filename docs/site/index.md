---
layout: home

hero:
  name: Gear
  text: Run one playbook across your Linux hosts.
  tagline: Agentless configuration management for Linux, in a single static binary.
  actions:
    - theme: brand
      text: Get Started
      link: /getting-started/
---

## A playbook

A playbook lists the tasks to run on each group of hosts. This play checks
the kernel release on every host in the `web` group.

```yaml
- name: Check the web servers
  groups: [web]
  post:
    - !shell
      name: Read the kernel release
      cmd: uname -r
      report:
        changed: false
```

The command only reads information. Setting `report.changed` to `false`
keeps it out of the change count.
