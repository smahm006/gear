//go:build system

// Package system_test exercises the compiled Gear binary against a single
// disposable Vagrant/libvirt Debian guest. Build with -tags=system; it
// never runs under plain "go test ./...".
package system_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// guestEnv carries the provisioned guest and CLI paths to the child.
type guestEnv struct {
	Host       string
	Port       string
	User       string
	KeyPath    string
	KnownHosts string
	Binary     string
	VagrantDir string
}

const guestEnvVar = "GEAR_SYSTEM_ENV"

// TestMain keeps guest cleanup in the parent so it survives a child panic.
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

	dir, err := os.MkdirTemp("", "gear-system-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()

	binary, _ := os.LookupEnv("GEAR_TEST_BINARY")
	if binary == "" {
		// Direct tagged go test runs have no Makefile build prerequisite.
		fmt.Println("[system] Building Gear...")
		binary = filepath.Join(dir, "gear")
		build := exec.Command("go", "build", "-o", binary, "./cmd/gear")
		build.Dir = "../.."
		build.Env = append(os.Environ(), "CGO_ENABLED=0")
		build.Stdout, build.Stderr = os.Stdout, os.Stderr
		if err := build.Run(); err != nil {
			return fmt.Errorf("building gear: %w", err)
		}
	}

	// libvirt derives the domain name from the project directory.
	project, err := os.ReadFile("Vagrantfile")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "Vagrantfile"), project, 0600); err != nil {
		return err
	}
	vg := vagrantEnv(dir)
	// Even a failed provisioner can leave a running domain.
	defer func() {
		fmt.Println("[system] Destroying Vagrant guest...")
		if destroy_err := vagrant(vg, "destroy", "-f"); destroy_err != nil {
			err = errors.Join(err, fmt.Errorf("vagrant destroy: %w", destroy_err))
			return
		}
		fmt.Println("[system] Guest destroyed.")
	}()
	started := time.Now()
	fmt.Println("[system] Starting and provisioning Vagrant guest...")
	if err := vagrant(vg, "up", "--provider=libvirt"); err != nil {
		return fmt.Errorf("vagrant up: %w", err)
	}

	fmt.Println("[system] Checking guest SSH access...")
	cfg, err := sshConfig(vg)
	if err != nil {
		return err
	}
	host_key, err := vagrantOutput(vg, "ssh", "-c", "cat /etc/ssh/ssh_host_ed25519_key.pub")
	if err != nil {
		return fmt.Errorf("reading guest host key: %w", err)
	}

	known_hosts := filepath.Join(dir, "known_hosts")
	if err := writeKnownHosts(known_hosts, cfg.host, cfg.port, host_key); err != nil {
		return err
	}

	raw, err := json.Marshal(guestEnv{
		Host: cfg.host, Port: cfg.port, User: cfg.user, KeyPath: cfg.identityFile,
		KnownHosts: known_hosts, Binary: binary, VagrantDir: dir,
	})
	if err != nil {
		return err
	}

	suite := exec.Command(os.Args[0], os.Args[1:]...)
	suite.Env = append(os.Environ(), "SSH_AUTH_SOCK=", guestEnvVar+"="+string(raw))
	suite.Stdout, suite.Stderr = os.Stdout, os.Stderr
	fmt.Printf("[system] Guest ready (%.1fs). Running tests...\n", time.Since(started).Seconds())
	return suite.Run()
}

func vagrantEnv(dir string) []string {
	return append(os.Environ(),
		"VAGRANT_CWD="+dir,
		"VAGRANT_VAGRANTFILE=Vagrantfile",
		"VAGRANT_DOTFILE_PATH="+filepath.Join(dir, ".vagrant"),
		"SSH_AUTH_SOCK=",
	)
}

func vagrant(env []string, args ...string) error {
	return runVagrant(os.Stdout, env, args...)
}

func vagrantOutput(env []string, args ...string) (string, error) {
	var out bytes.Buffer
	err := runVagrant(&out, env, args...)
	return out.String(), err
}

func runVagrant(stdout io.Writer, env []string, args ...string) error {
	timeout := time.Minute
	if args[0] == "up" {
		timeout = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "vagrant", args...)
	cmd.WaitDelay = 5 * time.Second
	cmd.Env = env
	cmd.Stdout, cmd.Stderr = stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return errors.Join(err, ctx.Err())
	}
	return nil
}

type sshConfigFields struct {
	host, port, user, identityFile string
}

func sshConfig(env []string) (sshConfigFields, error) {
	out, err := vagrantOutput(env, "ssh-config")
	if err != nil {
		return sshConfigFields{}, fmt.Errorf("vagrant ssh-config: %w", err)
	}
	var cfg sshConfigFields
	for _, line := range strings.Split(out, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok {
			continue
		}
		value = strings.Trim(strings.TrimSpace(value), `"`)
		switch key {
		case "HostName":
			cfg.host = value
		case "Port":
			cfg.port = value
		case "User":
			cfg.user = value
		case "IdentityFile":
			cfg.identityFile = value
		}
	}
	if cfg.host == "" || cfg.port == "" || cfg.user == "" || cfg.identityFile == "" {
		return sshConfigFields{}, fmt.Errorf("vagrant ssh-config: incomplete output: %q", out)
	}
	return cfg, nil
}

// writeKnownHosts pins the guest's own host key to its ssh-config address,
// bracket-and-port form so it matches regardless of the port vagrant chose.
func writeKnownHosts(path, host, port, host_key_line string) error {
	fields := strings.Fields(host_key_line)
	if len(fields) < 2 {
		return fmt.Errorf("malformed host key %q", host_key_line)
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
	var guest guestEnv
	if err := json.Unmarshal([]byte(raw), &guest); err != nil {
		t.Fatalf("decoding guest configuration: %v", err)
	}
	return guest
}
