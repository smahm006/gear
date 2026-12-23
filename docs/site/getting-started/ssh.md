# Your first SSH run

This walkthrough connects to a remote host, then creates one empty file in the
login user's home directory. It is separate from
[the local walkthrough](./local), which needs no remote access.

::: warning Use a disposable host
Run this against a virtual machine or test server that you can afford to
change. The names below are placeholders.
:::

## What you need

- Gear [installed](./) on your machine
- a disposable Linux host with a shell and GNU `stat`
- an account on it that accepts your SSH key. Root and sudo are not needed.
- access to the host's console, or another trusted way to read its key
  fingerprints

## 1. Name the target

Start in a new, empty directory. Replace the two values with your host's
address and account.

```sh
target=gear-target.example.com
login=deploy
mkdir gear-first-ssh
cd gear-first-ssh
```

Write an inventory. `target` is the name Gear prints, while
`gear_ssh_hostname` is the address it dials.

```sh
cat > inventory.yml <<END
remote:
  hosts:
    target:
      vars:
        gear_ssh_hostname: $target
        gear_ssh_user: $login
END
```

Gear does not read `~/.ssh/config`, so host aliases and settings from that file
do not apply. If the server listens on another port, add `gear_ssh_port` under
`vars` and pass `-p PORT` to `ssh-keyscan` and `ssh` below.

## 2. Make your key available

Load your key into an SSH agent.

```sh
ssh-add -l
```

If the list does not include your key, add it with `ssh-add PATH_TO_KEY`. If no
agent is running, start one with `eval "$(ssh-agent)"` first.

You can instead pass `--ssh-key PATH` to every `gear` command below. Gear reads
only unencrypted key files this way, so use the agent for a key with a
passphrase.

## 3. Trust the host

Collect the server's host keys into a file used only for this walkthrough.

```sh
ssh-keyscan -t ed25519,ecdsa,rsa "$target" > known_hosts
ssh-keygen -lf known_hosts
```

`ssh-keyscan` does not prove who answered. On the host's console, print the
real fingerprints.

```sh
for key in /etc/ssh/ssh_host_*_key.pub; do ssh-keygen -lf "$key"; done
```

Every fingerprint from your machine must appear in the console output. Stop if
one differs.

::: tip Record every key type
Keep all the scanned lines. Gear may negotiate a different key type from the
one `ssh` prefers, and then fails with `knownhosts: key mismatch` even though
`ssh` connects.
:::

Confirm that the login works with those keys.

```sh
ssh -o UserKnownHostsFile=known_hosts -o StrictHostKeyChecking=yes \
  "$login@$target" true
```

It should print nothing and ask for no password.

## 4. Write the playbook

```sh
cat > playbook.yml <<'END'
- name: First remote run
  groups: [remote]
  pre:
    - !facts
      name: Identify the target
      gather: [hostname]
    - !echo
      name: Show where Gear connected
      msg: "Connected to {{ .gear_facts.hostname }}"
  post:
    - !shell
      name: Create a private marker
      cmd: |
        umask 077
        if [ ! -e "gear-first-run.txt" ]; then
          touch -- "gear-first-run.txt" && echo created
        fi
      report:
        changed: eq .out "created\n"
END
```

The relative path resolves against the login user's home directory.

## 5. Validate, preview and apply

```sh
gear -i inventory.yml -p playbook.yml --syntax-check
```

This reports `syntax check passed` without connecting.

```sh
gear -i inventory.yml -p playbook.yml --known-hosts known_hosts --check -vv
```

The preview connects and queries the host. Confirm that the hostname in
`Connected to` is the machine you meant. The shell task shows
`would_execute`. Gear leaves the marker alone and reports `changed=0`.

```sh
gear -i inventory.yml -p playbook.yml --known-hosts known_hosts
gear -i inventory.yml -p playbook.yml --known-hosts known_hosts
```

The first run reports `changed=1` and the second `changed=0`. Check the result
independently.

```sh
ssh -o UserKnownHostsFile=known_hosts "$login@$target" \
  stat -c %a gear-first-run.txt
```

It prints `600`.

## Clean up

Remove the file from the host, then the local directory.

```sh
ssh -o UserKnownHostsFile=known_hosts "$login@$target" rm gear-first-run.txt
cd ..
rm -r gear-first-ssh
```

If you added a key to the agent only for this, remove it with
`ssh-add -d PATH_TO_KEY`.
