# Integration test container

Run `make test-integration` from the repository root with a local Docker
daemon. The engine suite builds the Debian 13 image, publishes SSH on an
ephemeral loopback port and waits for the OpenSSH banner.

The test copies the generated client key into a temporary directory and
pins the server's Ed25519 public key in a temporary known_hosts file. It
connects as `gear`, converges the marker twice, changes its mode through
`docker exec` and checks that Gear repairs it over SSH.

The parent test process removes the container even if the suite panics.
Docker may cache the image and its test keys. Use this image only for tests.
