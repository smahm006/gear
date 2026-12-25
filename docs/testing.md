# Testing Gear

Before changing tests, inspect the existing cases and the approved catalogue of
test infrastructure. Identify the defect that would escape if a case disappeared.
Choose the lowest level that can expose it. For commands and prerequisites,
see [Test suites](../tests/README.md).

## Choose the evidence

| Level | When and where | What it proves |
| --- | --- | --- |
| L1 | Every change, beside the owning Go package, including local end-to-end tests | Strict decoding, parameter validation, templating and type retention, decisions, calls, quoting, response parsing, errors and boundaries. Use Debian fixtures and simulated hosts. Cover roles and local playbook wiring. |
| L2 | Before merge, `tests/integration/`, tag `integration` | Exercise exported APIs over real SSH to three Debian containers, two sources and a shared delegation target. Check authentication, host keys, reuse, sudo, remote operations, retries, isolation, concurrent delegation and preview safety. Inspect state independently with `docker exec`. |
| L3 | Before release, `tests/system/`, tag `system` | Run the built static CLI against one disposable Debian Vagrant guest on libvirt. Use roles, multiple plays and services where relevant. Compare exit status, streams and events with observations over `vagrant ssh` through preview, apply, repeat, drift, repair and recovery after failure. |

Every module, including future modules, needs L1 and applicable evidence at
both remote levels. Exercise both execution orders (`task` and `host`), privilege
escalation, result registration and errors where applicable. A single CLI
workflow can exercise several modules together. A pure template function
can be fully tested at L1.

- **All modules** need positive and negative inputs and success and error
  responses. At L1 check exact remote query decisions, calls made or avoided
  and quoted commands. Verify local controls never dial.
- **Stateful modules** must create from absence, repeat unchanged, detect and
  repair drift, remove where supported and leave state untouched in check
  mode. Check reported changes, saved values and actual file or service state
  separately.
- **Imperative modules** must preserve real exit codes and separate streams.
  Check report overrides, retries, failure handling and skipped previews with
  no fabricated results. An unconditional command need not converge.
- **Control modules** must cover selectors, assertions, typed assignment,
  scope, visible diagnostics, explicit failures and check mode. Combine them
  with infrastructure tasks in a CLI workflow.

Every implementation ticket must name the behaviour, applicable levels and
required evidence. For example, a ticket for shell previews might require
L1 to verify that the runner skips command execution, L2 to check that a
marker file remains absent in both orders, and L3 to confirm that the CLI
reports the skipped task during a deployment preview.

Explain any additional case, the gap it fills and the existing alternatives.
Obtain owner approval before adding it.

## Put each feature in one place

Use one canonical test file per feature within each Go package. Start with
the matching production filename when it fits. Keep module tests beside
their implementations in `internal/tasks/modules`. In `internal/tasks`,
`block_test.go` owns block validation, inheritance, filtering and execution.
`tags_test.go` owns generic tag evaluation. Exercise shared mechanisms once
and keep distinct interactions with the feature that introduces them.
Respect internal and external test package boundaries and retain required
suite entry points. File length alone is no reason to split a feature.

Name functions `Test<Feature><Responsibility>`. Give subtests stable lowercase
English descriptions, including generated cases. For example, a subtest
called `inherits sudo from parent` in `TestBlockScope` would be selectable with

```sh
go test ./internal/tasks -run '^TestBlockScope$/^inherits_sudo_from_parent$' -v
```

Check the verbose output for the intended case. Go can succeed with no match.

## Arrange, Act, Assert

Separate the three phases of each case with blank lines. For example, a
shell preview case can check both the reported result and the filesystem.

1. **Arrange** a fresh temporary directory and a `!shell` task that creates
   a marker file inside it. Save the task result.
2. **Act** by running the playbook once with `--check`.
3. **Assert** that the saved result has `skipped: true` and the marker file
   is absent. Check for a missing file explicitly so a permission
   error cannot pass the test.

Use named table rows with keyed fields when inputs and expectations vary.
Keep both visible. Use separate named subtests when setup or checks differ
substantially. Several assertions can establish one behaviour. Keep
boundaries that catch distinct failures even when they execute the same lines.

### Check what the input proves

Consider two settings on an otherwise valid block with a valid child task.

| Input | Claim | What the result establishes |
| --- | --- | --- |
| `and: {retry: 0}` | An explicit zero still counts as a retry setting. | Expecting `ErrBlockRetryNotAllowed` catches a check that only rejects nonzero values. The same block without the setting should decode. |
| `and: {retry: 1, delay: 5}` | The block validator independently rejects delay. | Retry alone triggers the expected error. The case passes even if the validator ignores delay. |

Removing retry from the second input triggers `DelayRequiresRetryError`
during decoding, before block validation. Check which rule the input can
reach before claiming coverage.

Use explicit standard library checks. Prefer `errors.Is` and `errors.As` where
supported. Match text only when the message is contractual. Report the
operation, actual value and expected value. Use `t.Errorf` for independent
checks and `t.Fatal` or `t.Fatalf` when continuing is unsafe or meaningless.

For a regression, reproduce the bug end to end first and explain why the
suite missed it. Extend or correct an approved case with its feature where
possible. Show failure before the fix and success afterwards. Track production
fixes separately from mechanical test moves.

## Reuse and test data

Prefer production constructors, deterministic components and isolated local
resources. Reserve these files for approved infrastructure where needed.

| File | Responsibility |
| --- | --- |
| `helpers_test.go` | Helpers perform operations. Mark test helpers with `t.Helper()` so failures identify the caller. |
| `fixtures_test.go` | Fixtures establish state and register cleanup for resources they own. |
| `doubles_test.go` | Justify each substitute separately from its constructor. Use a descriptive name ending in Stub, Fake, Spy or Mock according to its behaviour. |

Get owner approval before introducing any reusable abstraction, framework
or generated double. For example, before adding a task decoding helper,
show the repeated callers, compare direct decoding and explain whether
callers need to inspect errors or stop on failure. A helper that stops on
failure cannot serve a rejection case.

Keep reuse local unless several packages need identical semantics. Before
sharing, check consumers, dependencies, import cycles and build tags.
Cross-package helpers need exported names in ordinary Go files. Keep them
out of production imports.

### Shared test support

Check the owning package first. [Shared test support](../tests/)
reserves `fixtures.go` for setup and cleanup, `helpers.go` for operations and
`doubles.go` for substitutes used across Go packages. These ordinary Go files
allow tests in other packages to import exported declarations.

Before sharing code, name at least two consuming packages in the ticket,
explain why they need the same behaviour and obtain owner approval. Keep
single-package support in the local `*_test.go` files. Only tests may import
the shared package.

### Test data

Keep simple inputs inline. Place external inputs in the nearest
`testdata/<singular_feature>/`. Convert the full test function name, including
`Test`, to snake_case. Use `.yaml` for YAML.

| Shape | Example |
| --- | --- |
| Single document | `testdata/block/test_block_scope.yaml` |
| Several documents | `testdata/block/test_block_scope/inherited_sudo.yaml` |
| Several files per case | `testdata/block/test_block_execution/check_mode/inventory.yaml` |

Limit case stems on disk to three words separated by at most two underscores.
This limit excludes function stems and Go subtest descriptions. Keep names
required by loaders and external tools inside fixtures. Review shared assets
individually. Copy immutable source data to `t.TempDir()` before modifying it.

## Isolation and execution

- Each case must work alone, after other cases and in shuffled runs. Keep a
  dependent workflow in one case. Use fresh mutable state, injected settings
  and clocks, `t.TempDir()`, `t.Setenv` and registered cleanup. Wait for bounded
  readiness signals instead of sleeping for an assumed duration.
- L1 uses loopback only. Never use developer SSH files, agents, credentials,
  real privileges, package managers or external hosts. Start no external
  processes at package initialisation. Ordinary runs must provision nothing.
- Isolate scenarios on shared targets. Suite parents own provisioning,
  readiness and teardown, including partial startup and child failure. Pin
  host keys. Derive guest inventory from Vagrant SSH configuration and disable
  synced folders. Run uncached remote suites sequentially via `make test`.
- Keep normal Go package concurrency and sequential cases within a package
  unless `t.Parallel()` is justified. Preserve the 50-host concurrency and
  bounded-memory regressions. Use race detection at L1 and L2. Shuffle
  top-level tests with `-shuffle=on` and record the seed for replay. Run
  selected cases independently since shuffle leaves rows and subtests in order.
- Keep passing output concise and failures actionable. Use native test logs
  for case diagnostics and `TestMain` for live provisioning, readiness, elapsed
  time and teardown. Preserve failure status and diagnostics through cleanup.
  Keep verbose case output available with `-v`. Never print credentials, private
  keys or unfiltered sensitive command output.

## Coverage and review

Compare L1 package and function coverage before and after a change using
the same packages and flags. Run from the repository root and keep the
profile outside the repository.

```sh
(
  profile=$(mktemp) || exit 1
  trap 'unlink "$profile"' EXIT
  go test -coverprofile="$profile" ./... && go tool cover -func="$profile"
)
```

Investigate missed behaviours and record meaningful changes. Approved cuts
can lower coverage. There is no percentage threshold or parity requirement.

## What lint checks

`make lint` rejects mechanical violations and names the file and the rule.

| Rule | What fails |
| --- | --- |
| Support files | A test file whose name suggests helpers, fixtures, doubles or utilities and is not in `approvedSupport`. |
| Entry points | `TestMain` in a file outside `approvedMains`. |
| Data location | A file directly under `testdata/`, without a feature directory. |
| Data names | A document or case directory not named after a test function in the same package, including data left behind by a rename. |
| Case stems | More than three lowercase words. YAML inputs at case level must end in `.yaml`. Files inside a case directory keep the names their loader needs. |
| Test dependencies | A test importing a third-party package that no production code imports. |
| Production imports | Production code importing `testing`, `net/http/httptest` or anything under `tests/` or `tools/`. |

The [catalogue](../tools/lint/catalogue.go) lists approved support files and
entry points. Its `sharedData` exception covers the deployment tree used
by both system workflows. Catalogue changes need owner approval.

Lint does not judge what a file or case means. Reviewers check feature
ownership, singular feature names, what a support file contains, whether a
double is named for its behaviour, necessity and duplication. They also
check test support declared in a feature file, since lint only sees its
filename.
