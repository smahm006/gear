#!/bin/sh
# Generates this container's own host keys and installs the test client's
# public key on first start. The image carries no key material of its own,
# so every container derived from it gets a distinct identity.
set -eu

mkdir -p /run/sshd
# Only ed25519: the test suite pins one host key per container, and letting
# sshd also offer ecdsa/rsa would let negotiation pick an algorithm the
# pinned known_hosts entry was never told about.
ssh-keygen -t ed25519 -N "" -f /etc/ssh/ssh_host_ed25519_key

install -d -m 700 -o gear -g gear /home/gear/.ssh
printf '%s\n' "$GEAR_TEST_PUBKEY" > /home/gear/.ssh/authorized_keys
chmod 600 /home/gear/.ssh/authorized_keys
chown gear:gear /home/gear/.ssh/authorized_keys

install -d -m 700 -o gear -g gear "/home/gear/${GEAR_TEST_PATH:-work}"

exec /usr/sbin/sshd -D -e
