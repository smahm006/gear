#!/bin/sh
# Generate a distinct host identity for each container at startup.
set -eu

mkdir -p /run/sshd
# Offer only the key type pinned by the suite.
ssh-keygen -t ed25519 -N "" -f /etc/ssh/ssh_host_ed25519_key

install -d -m 700 -o gear -g gear /home/gear/.ssh
printf '%s\n' "$GEAR_TEST_PUBKEY" > /home/gear/.ssh/authorized_keys
chmod 600 /home/gear/.ssh/authorized_keys
chown gear:gear /home/gear/.ssh/authorized_keys

install -d -m 700 -o gear -g gear "/home/gear/${GEAR_TEST_PATH:-work}"

exec /usr/sbin/sshd -D -e
