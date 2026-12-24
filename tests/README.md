# Test suites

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
codes, bounded streams, retries, report overrides, escalation and
preview. Control module tests combine real facts and command output
with `set`, `assert`, `echo`, `debug` and `fail`.

Coordination tests run both sources against `controller` in both orders.
They cover shared-target exclusion, delegated result ownership, handler
timing and role isolation, task and host order boundaries, values kept
across plays, retries under one fork and cancellation. Tasks record order
on the targets. Where one host must overtake another, the first waits for
a signal up to a fixed deadline, so task order runs take a few seconds per
barrier by design. Further inventory names for `controller` hold separate
target locks, which provides the control case for the exclusion test.

The SSH tests verify marker creation, an unchanged repeat, drift and repair,
distinct identities, host key and credential rejection, connection reuse
and reconnect, and rollback after partial startup. The image test checks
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
`vagrant ssh`. A smoke test creates a marker and repeats unchanged.

`system/testdata/deployment` holds a role based, multi play deployment of a
test owned systemd service. In both execution orders it runs a syntax
check, preview, apply, unchanged repeat, external drift, repair preview and
repair. A second workflow halts part way, then converges on the next run.
The workflows check exit status, both streams and JSONL against guest file
metadata, contents and service state. The service copies its configuration
on start and handlers append to a journal, so restarts and their order are
visible from the guest. Each deployment uses its own guest paths and unit
and removes them when its test ends.

## Release verification

Run these commands from the repository root with both backends available.

```sh
make lint
go test ./...
make test
make build
go test -race -shuffle=on -count=5 ./internal/engine ./internal/inventory ./internal/variables ./internal/playbook/... ./internal/tasks
GOFLAGS=-count=1 make test-all
```

Confirm the final output includes both tagged packages with elapsed times.
Compare Docker containers and libvirt domains before and after the run,
including after a controlled child failure. Check that temporary suite
directories disappear. Cached images and Vagrant boxes may remain.

Follow the [local walkthrough](../examples/README.md#try-it-on-debian) to
compare preview events, applied permissions and an unchanged repeat.
The CLI syntax test loads the shipped playbook offline. The example test
uses a temporary directory and synthetic host probes to check notifications,
shell results, directories and file modes through drift and repair.

Build `./cmd/gear` with `CGO_ENABLED=0` for each combination of
`GOOS=linux` or `darwin` and `GOARCH=amd64` or `arm64`. Use `file` to
verify the architecture and static linking of the Linux binaries.
