# Variables

Every host in a play has its own variables. Tasks read them as `.name`. See the
[variables guide](../guide/variable) for examples.

## Layers

From weakest to strongest:

| Layer | Set with | Scope |
| --- | --- | --- |
| Play defaults | `defaults` on the play | Tasks and handlers of the play |
| Role defaults | `defaults` in `role.yml` | One role invocation |
| Role variables | `vars` in `role.yml` | One role invocation |
| Role inputs | `vars` of the role entry | One role invocation |
| Group variables | Inventory group `vars`, parents first | Hosts of the group |
| Host variables | Inventory host `vars` | One host |
| Imported files | Play `vars_files`, in list order | One play |
| Play variables | Play `vars` | One play |
| Runtime values | `!set`, `!facts`, `save` | One host, until the run ends |
| Extra variables | `--extra-vars` | Whole run |

The first four layers only fill gaps. Any layer further down the table that sets
the same name wins.

## Merging

| Values | Result |
| --- | --- |
| Mapping over mapping | Merged key by key, at any depth |
| List, string, number, boolean or null | Replaces the weaker value whole |
| Runtime value over anything | Replaces the whole variable |

Gear prints a warning naming the winner when a name is set at two of these
levels: group, host, imported file, play, runtime and extra variables.

## Types and templates

YAML types are kept: strings, numbers, booleans, null, lists and mappings.
Extra variables are strings. Values in the inventory, playbook and variable
files are not templates. Only `!set` evaluates them, and a
[single action](./functions#typed-values) keeps its type.

## Lifetime

Runtime values last for the whole run and are visible in later plays, only for
the host that set them. `item` lasts for one loop iteration. `!set`, `!facts`
and `save` under a failed or skipped task behave as follows:

| Source | Skipped | Failed |
| --- | --- | --- |
| `!set`, `!facts` | Assigns nothing | Assigns nothing, even if ignored |
| `save` | Stores the result | Stores the result when there is one |

## Names Gear sets

| Name | Type | Value |
| --- | --- | --- |
| `item` | Any | Current element of a loop |
| `gear_facts` | Mapping | Facts gathered so far |
| `gear_check_mode` | Boolean | `true` under `--check` |
| `gear_sudo` | String | User the task runs as, empty without sudo |
| `gear_delegate_host` | String | Delegation target, only on delegated tasks |

The inventory [connection keys](./schema#connection-keys) are ordinary
variables too. `!set` and `save` refuse `item` and names starting with `gear_`.

## Fact names

Read these as `.gear_facts.name` after [`!facts`](../modules/facts) has gathered
them.

| Fact | Meaning |
| --- | --- |
| `os_type` | Kernel name, lower case |
| `kernel` | Kernel release |
| `arch` | Machine architecture |
| `os_flavor` | `ID` from `os-release` |
| `os_family` | `ID_LIKE`, or `ID` without one |
| `os_release` | `VERSION_ID` |
| `os_release_major` | Version before the first dot |
| `os_release_minor` | Version after the first dot |
| `hostname` | Short host name |
| `fqdn` | Fully qualified host name |

Values are strings. Without the `os-release` entry, `os_flavor`, `os_family`
and `os_release` are empty, while the major and minor versions are null.
