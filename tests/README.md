# Test suites

Read the [testing standard](../docs/testing.md) before adding or changing tests.

Run `make test-all` to run L1, L2 and L3 in sequence, even under parallel
make. Missing infrastructure fails the requested suite. Each target runs only
its own suite. The integration and system targets use `-count=1` to avoid
cached results and `-v` to show setup, individual tests and cleanup
as they happen.

## L1 - unit tests

Run `go test ./...` for the colocated tests or `make test` to include
`go vet` and race detection. These tests can run local shell commands and
use loopback connections. They use temporary files and injected settings
and require no external hosts, Docker, Vagrant or developer credentials.

## L2 - integration tests

Run `make test-integration` with a local Docker daemon. This enables the
`integration` build tag and the race detector.

The parent test process builds one Debian 13 image and starts three
containers with passwordless test sudo. The two sources, `web01` and
`web02`, and the shared target, `controller`, each have a separate host
key, working directory and dynamic loopback SSH port.

The private client key stays in a temporary directory. Only the public key
reaches the containers. The parent reads host keys through `docker exec`,
pins them in a temporary `known_hosts` and authenticates to every target
with a deadline. It passes the connection settings and container IDs to
the child in `GEAR_TEST_TARGETS`. A unique Docker label lets the parent
remove this run's containers even if the child crashes during a rollback
test. Docker may cache the image.

The tests drive Gear's exported APIs against `integration/testdata`.
Each module scenario runs in both execution orders on `web01` and
`web02`, in a fresh directory per run, and checks remote state with
`docker exec` rather than through Gear. Shell tests cover exit
codes, bounded streams, retries, report overrides, escalation, terminal
failure and preview. Control module tests combine real facts and command
output with `set`, `assert`, `echo`, `debug` and `fail`, and check that
each source keeps its own values after another play sets the same names.

Coordination tests run both sources against `controller` in both orders.
They cover shared-target exclusion, delegated result ownership, handler
timing and role isolation, task and host order boundaries, retries under
one fork and cancellation. Tasks record order
on the targets. Where one host must overtake another, the first waits for
a signal up to a fixed deadline, so task order runs take a few seconds per
barrier by design. Further inventory names for `controller` hold separate
target locks, which provides the control case for the exclusion test.

The SSH tests verify marker creation, an unchanged repeat, drift and repair,
distinct host keys, host key and credential rejection, and connection reuse
and reconnect. The startup test checks rollback after a partial failure.
The sudo test runs one source under the CLI user and the other under its
inventory override. The image test checks
each saved layer for conventional SSH private key filenames, including
files deleted by later layers.

## L3 - system tests

Run `make test-system` with Vagrant, libvirt, the `vagrant-libvirt` plugin
and access to the `debian/bookworm64` box. Make builds the static CLI and
passes its absolute path in `GEAR_TEST_BINARY`. Direct `-tags=system`
runs build a temporary static CLI when that variable is unset.

The parent copies `system/Vagrantfile` to a fresh project directory with
private machine state and disabled synced folders. It starts one guest,
derives its address and credentials from `vagrant ssh-config` and reads
the guest's Ed25519 public key through `vagrant ssh` for pinning. Vagrant
commands have deadlines. The parent schedules destruction before startup
so teardown also runs if provisioning or the child fails.

The child drives only the built CLI and reads the guest only through
`vagrant ssh`.

`system/testdata/deployment` holds a role based, multi play deployment of a
test owned systemd service. In both execution orders it runs a syntax
check, preview, apply, unchanged repeat, external drift, repair preview and
repair. The task order row applies and repeats without an order flag, and
each unchanged repeat passes `-v` so debug diagnostics appear there and
not on apply. A second workflow halts part way, then converges on the next run.
The workflows check exit status, both streams and JSONL against guest file
metadata, contents and service state. The service copies its configuration
on start and handlers append to a journal, so restarts and their order are
visible from the guest. Each deployment uses its own guest paths and unit
and removes them when its test ends.
