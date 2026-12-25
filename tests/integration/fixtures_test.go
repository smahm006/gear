//go:build integration

package integration_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/tasks"
)

// suiteEnv is everything the parent process provisioned and handed down to
// this child through the environment: the three running containers, the
// throwaway client key, the known_hosts pinning their host keys, and the
// image they were built from.
type suiteEnv struct {
	Label      string
	Targets    []target
	KeyPath    string
	KnownHosts string
	Image      string
}

func loadSuiteEnv(t *testing.T) suiteEnv {
	t.Helper()
	raw, _ := os.LookupEnv("GEAR_TEST_TARGETS")
	var env suiteEnv
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		t.Fatalf("parsing GEAR_TEST_TARGETS: %v", err)
	}
	return env
}

func (e suiteEnv) find(t *testing.T, role string) target {
	t.Helper()
	for _, tgt := range e.Targets {
		if tgt.Role == role {
			return tgt
		}
	}
	t.Fatalf("no target provisioned for role %q", role)
	return target{}
}

var sources = []string{"web01", "web02"}

type fixture struct {
	cfg   *cli.Config
	hosts string
	order string
	env   suiteEnv
	dirs  map[string]string
}

func newFixture(t *testing.T, order string) fixture {
	t.Helper()
	env := loadSuiteEnv(t)
	f := fixture{
		cfg:   &cli.Config{SSHUser: "gear", SSHKeyPath: env.KeyPath, KnownHostsPath: env.KnownHosts},
		order: order,
		env:   env,
		dirs:  make(map[string]string),
	}
	var hosts strings.Builder
	hosts.WriteString("targets:\n  hosts:\n")
	for _, role := range sources {
		tgt := env.find(t, role)
		host, port, err := net.SplitHostPort(tgt.Addr)
		if err != nil {
			t.Fatal(err)
		}
		dir := f.newDir(t, role)
		fmt.Fprintf(&hosts, "    %s:\n      vars: {gear_ssh_hostname: %q, gear_ssh_port: %q, dir: %q}\n", role, host, port, dir)
	}
	f.hosts = hosts.String()
	return f
}

func (f fixture) newDir(t *testing.T, role string) string {
	t.Helper()
	dir := fmt.Sprintf("/home/gear/%s/%s", role, rand.Text())
	f.exec(t, role, "install", "-d", "-o", "gear", "-g", "gear", dir)
	f.dirs[role] = dir
	t.Cleanup(func() {
		f.exec(t, role, "rm", "-rf", dir)
	})
	return dir
}

// exec observes or disturbs a target without going through Gear.
func (f fixture) exec(t *testing.T, role string, args ...string) string {
	t.Helper()
	out, err := docker(append([]string{"exec", f.env.find(t, role).ID}, args...)...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// snapshot captures names, types, permissions, ownership, sizes and
// modification times below the host's directory, so any write shows.
func (f fixture) snapshot(t *testing.T, role string) string {
	t.Helper()
	return f.exec(t, role, "find", f.dirs[role], "-printf", `%p %y %m %u %g %s %T@\n`)
}

func (f fixture) try(t *testing.T, book string, args ...string) (transcript, error) {
	t.Helper()
	return tryPlayContext(t.Context(), t, f.cfg, f.hosts, book, f.orderArgs(args)...)
}

func (f fixture) run(t *testing.T, book string, args ...string) transcript {
	t.Helper()
	return runPlay(t, f.cfg, f.hosts, book, f.orderArgs(args)...)
}

func (f fixture) orderArgs(args []string) []string {
	return append([]string{"--execution-order", f.order}, args...)
}

// untouched runs observe and fails if it wrote anything on any source.
func (f fixture) untouched(t *testing.T, observe func()) {
	t.Helper()
	before := make(map[string]string, len(sources))
	for _, host := range sources {
		before[host] = f.snapshot(t, host)
	}
	observe()
	for _, host := range sources {
		if after := f.snapshot(t, host); after != before[host] {
			t.Errorf("%s: check mode changed the target:\n%s\nwas:\n%s", host, after, before[host])
		}
	}
}

// failEverywhere runs a book that must leave no host alive at task.
func (f fixture) failEverywhere(t *testing.T, book, task string, args ...string) transcript {
	t.Helper()
	got, err := f.try(t, book, args...)
	var no_hosts *tasks.NoLiveHostsError
	if !errors.As(err, &no_hosts) || no_hosts.Task != task {
		t.Fatalf("Run = %v, want no live hosts at %s", err, task)
	}
	return got
}

const shared = "controller"

// coordination extends the module fixture with a shared target, recorded
// as the host variable "shared" on every host.
type coordination struct {
	fixture
}

// newCoordination separates the play's sources from its shared delegation target.
func newCoordination(t *testing.T, f fixture) coordination {
	t.Helper()
	dir := f.newDir(t, shared)
	var hosts strings.Builder
	add := func(name, role, extra string) {
		host, port, err := net.SplitHostPort(f.env.find(t, role).Addr)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&hosts, "    %s:\n      vars: {gear_ssh_hostname: %q, gear_ssh_port: %q, me: %s, dir: %q, shared: %q%s}\n",
			name, host, port, name, f.dirs[role], dir, extra)
	}
	hosts.WriteString("targets:\n  hosts:\n")
	add("web01", "web01", ", units: [a, b, c]")
	add("web02", "web02", ", units: [z]")
	hosts.WriteString("control:\n  hosts:\n")
	add(shared, shared, "")
	hosts.WriteString("aliases:\n  hosts:\n")
	for _, name := range []string{"board", "slot_web01", "slot_web02"} {
		add(name, shared, "")
	}
	f.hosts = hosts.String()
	return coordination{fixture: f}
}

// lines returns the lines a scenario appended to name in role's directory.
func (c coordination) lines(t *testing.T, role, name string) []string {
	t.Helper()
	return strings.Split(c.exec(t, role, "cat", c.dirs[role]+"/"+name), "\n")
}

// absent fails if any of the named files exists under role's directory.
func (c coordination) absent(t *testing.T, role string, names ...string) {
	t.Helper()
	for _, name := range names {
		if found := c.exec(t, role, "find", c.dirs[role], "-name", name); found != "" {
			t.Errorf("%s: %s exists, want absent", role, found)
		}
	}
}

func hostFor(t *testing.T, tgt target) *inventory.Host {
	t.Helper()
	host := inventory.NewHost(tgt.Role)
	h, port, err := net.SplitHostPort(tgt.Addr)
	if err != nil {
		t.Fatal(err)
	}
	host.Variables["gear_ssh_hostname"] = h
	host.Variables["gear_ssh_port"] = port
	return host
}

// generateClientKey creates a throwaway client keypair outside any image
// layer. Only its public half is ever handed to a container.
func generateClientKey(dir string) (key_path, public_line string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	block, err := ssh.MarshalPrivateKey(priv, "gear-integration-test")
	if err != nil {
		return "", "", err
	}
	key_path = filepath.Join(dir, "id_ed25519")
	if err := os.WriteFile(key_path, pem.EncodeToMemory(block), 0600); err != nil {
		return "", "", err
	}
	ssh_pub, err := ssh.NewPublicKey(pub)
	if err != nil {
		return "", "", err
	}
	return key_path, strings.TrimSpace(string(ssh.MarshalAuthorizedKey(ssh_pub))), nil
}

// Register each container before starting it. Even a failed start or
// port lookup leaves a container that the parent must remove.
func startTargets(label, public_key string, specs []roleImage) ([]target, error) {
	targets := make([]target, len(specs))
	for i, spec := range specs {
		fmt.Printf("[integration] Starting %s...\n", spec.role)
		id, err := docker("create", "--pull=never",
			"--hostname", spec.role, "--label", label,
			"-e", "GEAR_TEST_PUBKEY="+public_key, "-e", "GEAR_TEST_PATH="+spec.role,
			"-p", "127.0.0.1::22", spec.image)
		if err != nil {
			return nil, errors.Join(err, stopTargets(targets[:i]))
		}
		targets[i] = target{Role: spec.role, ID: id}
		if err := targets[i].start(); err != nil {
			return nil, errors.Join(err, stopTargets(targets[:i+1]))
		}
	}
	return targets, nil
}

func writeKnownHosts(path string, targets []target) error {
	var sb strings.Builder
	for _, t := range targets {
		host, port, err := net.SplitHostPort(t.Addr)
		if err != nil {
			return err
		}
		fmt.Fprintf(&sb, "[%s]:%s %s\n", host, port, t.HostKey)
	}
	return os.WriteFile(path, []byte(sb.String()), 0600)
}
