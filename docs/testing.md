# Testing Gear

Before changing tests, inspect the existing cases and approved test support.
Every case must catch a defect that would otherwise escape, at the lowest level
that can expose it. Commands and prerequisites are in
[Test suites](../tests/README.md).

**Owner approval** is required for extra cases, new reusable abstractions
(including frameworks and generated doubles), cross-package sharing and lint
catalogue changes. Explain the gap and why existing alternatives fall short.
Moving approved evidence to its owning file needs no further approval.

## Choose the evidence

| Level | When and where | What it proves |
| --- | --- | --- |
| L1 | Every change, beside the owning package | Decoding, validation, templating and type retention, decisions, calls, quoting, response parsing, errors and boundaries. Uses Debian fixtures and simulated hosts. Includes local end-to-end tests of roles and playbook wiring. |
| L2 | Before merge, `tests/integration/`, tag `integration` | Exported APIs over real SSH to three Debian containers, two sources and a shared delegation target: authentication, host keys, reuse, sudo, remote operations, retries, isolation, concurrent delegation and preview safety. Inspect state independently with `docker exec`. |
| L3 | Before release, `tests/system/`, tag `system` | The built static CLI against a disposable Debian Vagrant guest on libvirt, with roles, multiple plays and services where relevant. Compare exit status, streams and events with `vagrant ssh` observations through preview, apply, repeat, drift, repair and recovery after failure. |

Every module needs L1 and applicable evidence at both remote levels, covering
both execution orders (`task` and `host`), privilege escalation, result
registration and errors where applicable. One CLI workflow can exercise several
modules. A pure template function needs only L1.

- **All modules:** positive and negative inputs, success and error responses. At
  L1, check exact remote query decisions, calls made or avoided and quoted
  commands. Local controls must never dial.
- **Stateful:** create from absence, repeat unchanged, detect and repair drift,
  remove where supported, change nothing in check mode. Check reported changes,
  saved values and actual state separately.
- **Imperative:** real exit codes, separate streams, report overrides, retries,
  failure handling and skipped previews with no fabricated results. An
  unconditional command need not converge.
- **Control:** selectors, assertions, typed assignment, scope, visible
  diagnostics, explicit failures and check mode. Combine with infrastructure
  tasks in a CLI workflow.

Every implementation ticket names the behaviour, applicable levels and required
evidence. For shell previews: L1 checks the runner skips execution, L2 that no
marker file appears in either order, L3 that the CLI reports the skip.

## Put each feature in one place

Use one test file per feature per package, beside the implementation that owns
the behaviour. Ticket paths are provisional: identify the owner before writing
and after refactoring, and record any move and its reason in the ticket.

- A distinct feature in a new `foo.go` gets `foo_test.go`. Splitting an existing
  feature's code, or a long test file, does not justify splitting its tests.
- Module tests stay in `internal/tasks/modules`. In `internal/tasks`,
  `block_test.go` owns block validation, inheritance, filtering and execution,
  and `tags_test.go` owns generic tag evaluation.
- Respect internal and external test package boundaries and keep required suite
  entry points.

Test shared mechanisms once, and distinct interactions with the feature that
introduces them. For example, test how retries work once, not again for every
module that can be retried.

Name functions `Test<Feature><Responsibility>` and give all subtests, including
generated ones, stable lowercase English descriptions. Select one with:

```sh
go test ./internal/tasks -run '^TestBlockScope$/^inherits_sudo_from_parent$' -v
```

Confirm the case appears in the output. Go can succeed with no match.

## Arrange, Act, Assert

Separate the phases with blank lines. For a shell preview:

1. **Arrange** a temporary directory and a `!shell` task that creates a marker
   file in it and saves its result.
2. **Act** by running the playbook once with `--check`.
3. **Assert** that the result has `skipped: true` and the marker is absent. Check
   for a missing file explicitly so a permission error cannot pass.

Use named table rows with keyed fields, keeping inputs and expectations visible.
Use separate subtests when setup or checks differ substantially. Several
assertions can establish one behaviour. Keep boundaries that catch distinct
failures even when they execute the same lines.

Check which rule an input reaches before claiming coverage. On an otherwise
valid block with a valid child task:

- `and: {retry: 0}` expecting `ErrBlockRetryNotAllowed` is sound. It catches a
  check that only rejects nonzero values.
- `and: {retry: 1, delay: 5}` does not prove delay is rejected, since retry alone
  triggers the error. Delay alone fails earlier, in decoding.

Use explicit standard library checks, preferring `errors.Is` and `errors.As`.
Match text only when the message is contractual. Report the operation, actual and
expected values. Use `t.Errorf` for independent checks and `t.Fatal` when
continuing is unsafe or meaningless.

For a regression, first reproduce the bug end to end and explain why the suite
missed it. Prefer extending or correcting an approved case. Show failure before
the fix and success after. Track fixes separately from mechanical test moves.

## Reuse and test data

Prefer production constructors, deterministic components and isolated local
resources. Approved support lives in these files:

| Local | Shared in [`tests/`](../tests/) | Responsibility |
| --- | --- | --- |
| `helpers_test.go` | `helpers.go` | Operations. Call `t.Helper()` so failures identify the caller. |
| `fixtures_test.go` | `fixtures.go` | State, with cleanup registered for owned resources. |
| `doubles_test.go` | `doubles.go` | Substitutes, each justified separately from its constructor and named Stub, Fake, Spy or Mock according to behaviour. |

To propose an abstraction, show the repeated callers and compare the direct
alternative. Check what callers need: a decoding helper that stops on failure
cannot serve a rejection case.

Keep support local unless at least two packages, named in the ticket, need
identical semantics. Explain why, and check dependencies, import cycles and build
tags. Shared support uses exported names in ordinary Go files so other packages'
tests can import it. Production code must not.

Keep simple inputs inline. Put external inputs in the nearest
`testdata/<singular_feature>/`, named after the full test function in snake_case:

| Shape | Example |
| --- | --- |
| Single document | `testdata/block/test_block_scope.yaml` |
| Several documents | `testdata/block/test_block_scope/inherited_sudo.yaml` |
| Several files per case | `testdata/block/test_block_execution/check_mode/inventory.yaml` |

Use `.yaml` for YAML. Limit case stems to three words separated by underscores.
Function stems, subtest descriptions and names required by loaders or external
tools are exempt. Review shared assets individually. Copy immutable source data
to `t.TempDir()` before modifying it.

## Isolation and execution

- **Independence:** cases must pass alone, after others and shuffled. Keep a
  dependent workflow in one case. Use fresh state, injected settings and clocks,
  `t.TempDir()`, `t.Setenv` and registered cleanup. Wait on bounded readiness
  signals, never assumed durations.
- **L1:** loopback only. Never use developer SSH files, agents, credentials, real
  privileges, package managers or external hosts. Start no external processes at
  package initialisation. Ordinary runs provision nothing.
- **Remote suites:** isolate scenarios on shared targets. Suite parents own
  provisioning, readiness and teardown, including after partial startup or child
  failure. Pin host keys, derive guest inventory from Vagrant SSH configuration
  and disable synced folders. Run uncached and sequentially via `make test`.
- **Concurrency:** run packages concurrently and cases sequentially unless
  `t.Parallel()` is justified. Preserve the 50-host concurrency and
  bounded-memory regressions. Use race detection at L1 and L2.
- **Shuffling:** use `-shuffle=on` and record the seed for replay. It leaves rows
  and subtests in order, so also run selected cases alone.
- **Output:** concise on success, actionable on failure, verbose with `-v`. Use
  test logs for case diagnostics and `TestMain` for live provisioning, readiness,
  elapsed time and teardown. Preserve failure status and diagnostics through
  cleanup. Never print credentials, private keys or unfiltered sensitive output.

## Review the test diff

Before closing a ticket, compare the final diff with the agreed evidence,
including changes to existing cases and test data. Answer in the ticket, grouping
cases that share a rationale:

1. Which production feature owns each behaviour, and where is it tested now?
2. Which defect would escape without this case, subtest or assertion?
3. Does another case already catch it? What distinct failure can a consumer or
   higher-level workflow expose?
4. Does each added input affect setup, the path exercised or an assertion?
5. Which proposed placements changed, and why?
6. After moves or consolidation, where does each required observation survive?
   Check for lost assertions, unused support and approval gaps.

Remove redundant setup and duplicate checks, but preserve distinct observations,
including wiring and end-to-end evidence. Run moved cases individually with `-v`
and update their test data paths.

## Coverage and review

Compare L1 package and function coverage before and after a change with the same
packages and flags. From the repository root, keeping the profile outside it:

```sh
(
  profile=$(mktemp) || exit 1
  trap 'unlink "$profile"' EXIT
  go test -coverprofile="$profile" ./... && go tool cover -func="$profile"
)
```

Investigate missed behaviours and record meaningful changes. Approved cuts can
lower coverage. There is no threshold or parity requirement.

## What lint checks

`make lint` names the file and the rule it breaks.

| Rule | What fails |
| --- | --- |
| Support files | A test file named like helpers, fixtures, doubles or utilities that is not in `approvedSupport`. |
| Entry points | `TestMain` outside `approvedMains`. |
| Data location | A file directly under `testdata/`. |
| Data names | A document or case directory not named after a test function in the same package, including leftovers from a rename. |
| Case stems | More than three lowercase words, or case-level YAML not ending in `.yaml`. Files inside a case directory are exempt. |
| Test dependencies | A test importing a third-party package that no production code imports. |
| Production imports | Production code importing `testing`, `net/http/httptest` or anything under `tests/` or `tools/`. |

The [catalogue](../tools/lint/catalogue.go) lists approved support files and
entry points. Its `sharedData` exception covers the deployment tree used by both
system workflows.

Lint cannot judge meaning. Reviewers check feature ownership, singular feature
names, support file contents, double names, necessity and duplication. They also
look for test support declared in feature files, since lint sees only filenames.
