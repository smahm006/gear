# Vagrant development VM

Install Vagrant and a provider that supports `debian/bookworm64`, such as
libvirt with the `vagrant-libvirt` plugin. The [Vagrantfile](Vagrantfile)
defines one Debian guest with folder sharing disabled.

From the repository root, validate the configuration and start the VM.
Vagrant downloads the box on first use.

```sh
cd vagrant
vagrant validate
vagrant up
vagrant ssh -c 'id -un'
vagrant ssh-config
```

For a Gear run, use the reported `HostName` as the inventory host and pass
`User`, `Port` and `IdentityFile` via `--user`, `--ssh-port` and `--ssh-key`.
Gear does not read SSH config files.

Run `vagrant halt` to stop the guest or `vagrant destroy` to delete it.
