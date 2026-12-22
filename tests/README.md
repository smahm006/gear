# Test suites

Gear uses three test levels, split by how much they depend on.

## L1 - unit tests

Plain `go test ./...` or `make test`. Every colocated `_test.go` file beside
the package it tests, including local end-to-end proofs such as
`internal/engine/e2e_test.go`. No external process, no Docker, no real SSH
and no developer credentials. Loopback connections, `t.TempDir()`,
`t.Setenv` and injected configuration only. Runs on every change.

## L2 - integration tests (`tests/integration`, `integration` build tag)

`make test-integration`. Needs a local Docker daemon. `TestMain` in
`main_test.go` builds the Debian 13 image from `tests/integration/Dockerfile`,
starts a container with SSH published on an ephemeral loopback port, waits
for the OpenSSH banner and then re-execs the test binary as a child with
`GEAR_TEST_CONTAINER` set so the parent keeps ownership of the container even
if a test panics.

`ssh_test.go` proves file convergence over real SSH using the Debian 13
container: creation, an unchanged repeat, an externally introduced drift
(`docker exec chmod`) and the repair that follows. It drives Gear through
the same exported APIs (`internal/cli`, `internal/inventory`,
`internal/playbook`, `internal/playbook/state`, `internal/events`) the CLI
binary uses, against its own fixture under `tests/integration/testdata`,
rather than reaching into `internal/engine`'s unexported test helpers.

The test copies the generated client key into a temporary directory and
pins the server's Ed25519 host key in a temporary known_hosts file before
connecting as `gear`. Docker may cache the image and its test keys - use
this image only for tests.

Run with `make test-integration`, which passes `-count=1` so results are
never cached and `-race`.

## L3 - system tests (`tests/system`, `system` build tag)

`make test-system`. Exercises the compiled Gear CLI against a Vagrant guest.
Added in a later milestone unit, along with a sequential `make test-all`.
