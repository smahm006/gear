//go:build system

// Package system_test exercises the compiled Gear binary against a single
// disposable Vagrant/libvirt Debian guest. Build with -tags=system; it
// never runs under plain "go test ./...".
package system_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// guestEnv is everything the parent process provisioned and handed down to
// this child through the environment: the connection details for the one
// running guest, pinned through vagrant ssh-config and its host's own
// ed25519 key, plus the path to the Gear binary built for this run.
type guestEnv struct {
	Host       string
	Port       string
	User       string
	KeyPath    string
	KnownHosts string
	Binary     string
	VagrantDir string
	DotfileDir string
}

const guestEnvVar = "GEAR_SYSTEM_ENV"

// TestMain keeps Vagrant and libvirt ownership in the parent, mirroring
// tests/integration's Docker split: a panic in a child test terminates that
// child OS process without ever reaching the parent's defers, so guest and
// credential cleanup here survives a crashing test regardless.
func TestMain(m *testing.M) {
	if _, child := os.LookupEnv(guestEnvVar); child {
		os.Exit(m.Run())
	}
	if err := runSuite(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runSuite() (err error) {
	if _, err := exec.LookPath("vagrant"); err != nil {
		return fmt.Errorf("vagrant not found in PATH: install Vagrant and a libvirt provider to run L3 tests: %w", err)
	}

	vagrantDir, err := filepath.Abs(".")
	if err != nil {
		return err
	}

	repoRoot := filepath.Join(vagrantDir, "..", "..")
	binDir, err := os.MkdirTemp("", "gear-system-bin-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(binDir)
	binary := filepath.Join(binDir, "gear")
	build := exec.Command("go", "build", "-o", binary, "./cmd/gear")
	build.Dir = repoRoot
	build.Stdout, build.Stderr = os.Stdout, os.Stderr
	if err := build.Run(); err != nil {
		return fmt.Errorf("building gear: %w", err)
	}

	dotfileDir, err := os.MkdirTemp("", "gear-system-")
	if err != nil {
		return err
	}
	// Isolates this run's libvirt domain and machine state from any other
	// Vagrant project on the box, including a developer's own manual use of
	// this same Vagrantfile - vagrant up never touches a VM it did not
	// itself create under this dotfile path.
	vg := vagrantEnv(vagrantDir, dotfileDir)

	if err := vagrant(vg, "up", "--provider=libvirt"); err != nil {
		os.RemoveAll(dotfileDir)
		return fmt.Errorf("vagrant up: %w", err)
	}
	defer func() {
		if destroyErr := vagrant(vg, "destroy", "-f"); destroyErr != nil {
			err = errors.Join(err, fmt.Errorf("vagrant destroy: %w", destroyErr))
		}
		if cleanupErr := os.RemoveAll(dotfileDir); cleanupErr != nil {
			err = errors.Join(err, cleanupErr)
		}
	}()

	cfg, err := sshConfig(vg)
	if err != nil {
		return err
	}
	hostKey, err := vagrantSSHOutput(vg, "cat", "/etc/ssh/ssh_host_ed25519_key.pub")
	if err != nil {
		return fmt.Errorf("reading guest host key: %w", err)
	}

	knownHosts := filepath.Join(dotfileDir, "known_hosts")
	if err := writeKnownHosts(knownHosts, cfg.host, cfg.port, hostKey); err != nil {
		return err
	}

	guestEnvValue := strings.Join([]string{
		"HOST=" + cfg.host,
		"PORT=" + cfg.port,
		"USER=" + cfg.user,
		"KEY=" + cfg.identityFile,
		"KNOWN_HOSTS=" + knownHosts,
		"BINARY=" + binary,
		"VAGRANT_DIR=" + vagrantDir,
		"DOTFILE_DIR=" + dotfileDir,
	}, "\n")

	suite := exec.Command(os.Args[0], os.Args[1:]...)
	suite.Env = append(os.Environ(), guestEnvVar+"="+guestEnvValue)
	suite.Stdout, suite.Stderr = os.Stdout, os.Stderr
	return suite.Run()
}

// vagrantEnv names the environment that pins every vagrant invocation to
// this run's Vagrantfile and its own isolated dotfile directory.
func vagrantEnv(vagrantDir, dotfileDir string) []string {
	return append(os.Environ(),
		"VAGRANT_CWD="+vagrantDir,
		"VAGRANT_DOTFILE_PATH="+dotfileDir,
	)
}

func vagrant(env []string, args ...string) error {
	cmd := exec.Command("vagrant", args...)
	cmd.Env = env
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

func vagrantOutput(env []string, args ...string) (string, error) {
	cmd := exec.Command("vagrant", args...)
	cmd.Env = env
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func vagrantSSHOutput(env []string, remoteArgs ...string) (string, error) {
	args := append([]string{"ssh", "-c"}, strings.Join(remoteArgs, " "))
	out, err := vagrantOutput(env, args...)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

type sshConfigFields struct {
	host, port, user, identityFile string
}

// sshConfig parses "vagrant ssh-config" rather than hard-coding a libvirt
// address: it is the one interface D31 asks the inventory to come from, and
// the only source for the guest's generated-on-first-boot private key path.
func sshConfig(env []string) (sshConfigFields, error) {
	out, err := vagrantOutput(env, "ssh-config")
	if err != nil {
		return sshConfigFields{}, fmt.Errorf("vagrant ssh-config: %w", err)
	}
	var cfg sshConfigFields
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		switch fields[0] {
		case "HostName":
			cfg.host = fields[1]
		case "Port":
			cfg.port = fields[1]
		case "User":
			cfg.user = fields[1]
		case "IdentityFile":
			cfg.identityFile = fields[1]
		}
	}
	if cfg.host == "" || cfg.port == "" || cfg.user == "" || cfg.identityFile == "" {
		return sshConfigFields{}, fmt.Errorf("vagrant ssh-config: incomplete output: %q", out)
	}
	return cfg, nil
}

// writeKnownHosts pins the guest's own host key to its ssh-config address,
// bracket-and-port form so it matches regardless of the port vagrant chose.
func writeKnownHosts(path, host, port, hostKeyLine string) error {
	fields := strings.Fields(hostKeyLine)
	if len(fields) < 2 {
		return fmt.Errorf("malformed host key %q", hostKeyLine)
	}
	line := fmt.Sprintf("[%s]:%s %s %s\n", host, port, fields[0], fields[1])
	return os.WriteFile(path, []byte(line), 0600)
}

func loadGuestEnv(t *testing.T) guestEnv {
	t.Helper()
	raw, ok := os.LookupEnv(guestEnvVar)
	if !ok {
		t.Fatal("GEAR_SYSTEM_ENV not set: this test must run under TestMain's child process")
	}
	values := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		key, value, found := strings.Cut(line, "=")
		if found {
			values[key] = value
		}
	}
	return guestEnv{
		Host:       values["HOST"],
		Port:       values["PORT"],
		User:       values["USER"],
		KeyPath:    values["KEY"],
		KnownHosts: values["KNOWN_HOSTS"],
		Binary:     values["BINARY"],
		VagrantDir: values["VAGRANT_DIR"],
		DotfileDir: values["DOTFILE_DIR"],
	}
}

// checkRemoteMarker verifies path's existence on the guest independently of
// anything Gear reported, the same way tests/integration reaches past the
// tool under test with its own docker exec.
func checkRemoteMarker(t *testing.T, e guestEnv, path string) bool {
	t.Helper()
	env := vagrantEnv(e.VagrantDir, e.DotfileDir)
	_, err := vagrantOutput(env, "ssh", "-c", "test -f "+path)
	return err == nil
}
