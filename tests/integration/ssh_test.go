//go:build integration

package integration_test

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook"
	"github.com/smahm006/gear/internal/playbook/state"
)

// suiteEnv is everything the parent process provisioned and handed down to
// this child through the environment: the three running containers, the
// throwaway client key, the known_hosts pinning their host keys, and the
// image they were built from.
type suiteEnv struct {
	Targets    []target
	KeyPath    string
	KnownHosts string
	Image      string
}

func loadSuiteEnv(t *testing.T) suiteEnv {
	t.Helper()
	raw, _ := os.LookupEnv("GEAR_TEST_TARGETS")
	var targets []target
	if err := json.Unmarshal([]byte(raw), &targets); err != nil {
		t.Fatalf("parsing GEAR_TEST_TARGETS: %v", err)
	}
	keyPath, _ := os.LookupEnv("GEAR_TEST_KEY")
	knownHosts, _ := os.LookupEnv("GEAR_TEST_KNOWN_HOSTS")
	image, _ := os.LookupEnv("GEAR_TEST_IMAGE")
	return suiteEnv{Targets: targets, KeyPath: keyPath, KnownHosts: knownHosts, Image: image}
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

// hostFor builds an inventory host that dials tgt's address regardless of
// its inventory name, so a test can name hosts for what they prove rather
// than for which container backs them.
func hostFor(name string, tgt target) *inventory.Host {
	host := inventory.NewHost(name)
	h, port, err := net.SplitHostPort(tgt.Addr)
	if err != nil {
		panic(err)
	}
	host.Variables["gear_ssh_hostname"] = h
	host.Variables["gear_ssh_port"] = port
	return host
}

type transcript struct {
	results []events.TaskStatus
	summary events.Summary
}

func (r *transcript) Handle(env events.Envelope) {
	switch e := env.Event.(type) {
	case events.TaskStatus:
		r.results = append(r.results, e)
	case events.Summary:
		r.summary = e
	}
}

func runPlay(t *testing.T, cfg *cli.Config, hosts, book string, args ...string) transcript {
	t.Helper()
	path := filepath.Join(t.TempDir(), "inventory.yml")
	if err := os.WriteFile(path, []byte(hosts), 0600); err != nil {
		t.Fatal(err)
	}
	inv := inventory.NewInventory()
	if err := inv.Load(path); err != nil {
		t.Fatal(err)
	}
	flags, err := cli.Parse(append([]string{"-i", path, "-p", book}, args...))
	if err != nil {
		t.Fatal(err)
	}
	p := playbook.NewPlaybook()
	if err := p.Load(flags, cfg, inv); err != nil {
		t.Fatal(err)
	}
	var got transcript
	rs := state.NewRunState(flags, cfg, inv, &got)
	if err := p.Run(t.Context(), rs); err != nil {
		rs.Stop()
		t.Fatalf("Run: %v", err)
	}
	rs.Stop()
	return got
}

// TestSSHConvergence proves shell convergence over real SSH against a
// throwaway Debian container: creation, an unchanged repeat, an externally
// introduced drift and the repair that follows.
func TestSSHConvergence(t *testing.T) {
	env := loadSuiteEnv(t)
	web01 := env.find(t, "web01")
	host, port, err := net.SplitHostPort(web01.Addr)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &cli.Config{SSHUser: "gear", SSHPort: port, SSHKeyPath: env.KeyPath, KnownHostsPath: env.KnownHosts}
	path := "/home/gear/web01/marker"
	hosts := fmt.Sprintf("targets:\n  env:\n    MARKER: %q\n  hosts: [%q]\n", path, host)

	for i, changed := range []int{1, 0, 1} {
		if i == 2 {
			if _, err := docker("exec", web01.ID, "chmod", "0600", path); err != nil {
				t.Fatal(err)
			}
		}
		got := runPlay(t, cfg, hosts, "testdata/converge.yml", "--extra-vars", "marker="+path, "--strategy", cli.StrategyLockstep)
		want := events.HostCounts{OK: 2 - changed, Changed: changed}
		if len(got.results) != 2 || !maps.Equal(got.summary.Counts, map[string]events.HostCounts{host: want}) {
			t.Fatalf("run %d = %+v, want two results and %+v", i+1, got, want)
		}
		marker, shell := got.results[0], got.results[1]
		verdict := events.VerdictOK
		if changed == 1 {
			verdict = events.VerdictChanged
		}
		if marker.Task != "marker" || marker.Verdict != verdict {
			t.Errorf("run %d marker = %+v, want %v", i+1, marker, verdict)
		}
		if shell.Task != "inspect" || shell.Verdict != events.VerdictOK || shell.Stdout != "640\n" {
			t.Errorf("run %d inspect = %+v, want ok and mode 640", i+1, shell)
		}
	}
}

// TestDistinctIdentities proves web01 and web02 are genuinely separate
// machines, not one container reused under two names: each reports its own
// hostname over its own pinned host key.
func TestDistinctIdentities(t *testing.T) {
	env := loadSuiteEnv(t)
	web01, web02 := env.find(t, "web01"), env.find(t, "web02")
	h1, p1, _ := net.SplitHostPort(web01.Addr)
	h2, p2, _ := net.SplitHostPort(web02.Addr)
	if web01.HostKey == web02.HostKey {
		t.Fatalf("web01 and web02 share a host key: %q", web01.HostKey)
	}

	cfg := &cli.Config{SSHUser: "gear", SSHKeyPath: env.KeyPath, KnownHostsPath: env.KnownHosts}
	hosts := fmt.Sprintf(
		"targets:\n  hosts:\n    web01:\n      vars:\n        gear_ssh_hostname: %q\n        gear_ssh_port: %q\n    web02:\n      vars:\n        gear_ssh_hostname: %q\n        gear_ssh_port: %q\n",
		h1, p1, h2, p2,
	)
	got := runPlay(t, cfg, hosts, "testdata/whoami.yml", "--strategy", cli.StrategyLockstep)
	if len(got.results) != 2 {
		t.Fatalf("got %d results, want 2", len(got.results))
	}
	byHost := make(map[string]string)
	for _, r := range got.results {
		byHost[r.Host] = strings.TrimSpace(r.Stdout)
	}
	if byHost["web01"] != "web01" || byHost["web02"] != "web02" {
		t.Errorf("hostnames = %+v, want web01 and web02 to each report their own name", byHost)
	}
}

// TestWrongHostKeyRejected proves a known_hosts entry pinned to one
// container's key is rejected when presented by a different one, exactly
// the attack a shared client key and distinct host keys exist to catch.
func TestWrongHostKeyRejected(t *testing.T) {
	env := loadSuiteEnv(t)
	web01, web02 := env.find(t, "web01"), env.find(t, "web02")
	h2, p2, _ := net.SplitHostPort(web02.Addr)

	dir := t.TempDir()
	mismatched := filepath.Join(dir, "known_hosts")
	line := fmt.Sprintf("[%s]:%s %s\n", h2, p2, web01.HostKey)
	if err := os.WriteFile(mismatched, []byte(line), 0600); err != nil {
		t.Fatal(err)
	}

	cfg := &cli.Config{SSHUser: "gear", SSHKeyPath: env.KeyPath, KnownHostsPath: mismatched}
	host := hostFor("web02", web02)
	err := connection.NewSSH(host, cfg).Connect(t.Context())
	if err == nil || !strings.Contains(err.Error(), "mismatch") {
		t.Fatalf("Connect with web01's pinned key against web02 = %v, want a host key mismatch", err)
	}
}

// TestInvalidCredentialsRejected proves a key that was never installed as
// an authorized key is refused.
func TestInvalidCredentialsRejected(t *testing.T) {
	env := loadSuiteEnv(t)
	web01 := env.find(t, "web01")

	strangerKey, _, err := generateClientKey(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	cfg := &cli.Config{SSHUser: "gear", SSHKeyPath: strangerKey, KnownHostsPath: env.KnownHosts}
	host := hostFor("web01", web01)
	err = connection.NewSSH(host, cfg).Connect(t.Context())
	if err == nil {
		t.Fatal("Connect with an unauthorized key succeeded, want rejection")
	}
}

// TestConnectionReuseAndReconnect proves one cache keeps a single
// authenticated connection warm across uses, while a fresh cache - the
// shape of a brand new run - dials again.
func TestConnectionReuseAndReconnect(t *testing.T) {
	env := loadSuiteEnv(t)
	web01 := env.find(t, "web01")
	cfg := &cli.Config{SSHUser: "gear", SSHKeyPath: env.KeyPath, KnownHostsPath: env.KnownHosts}
	host := hostFor("web01", web01)

	accepts := func() int {
		out, err := dockerLogs(web01.ID)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(out, "Accepted publickey")
	}

	before := accepts()
	cache := connection.NewCache(cfg)
	target := cache.For(host)
	if _, err := target.Connect(t.Context(), ""); err != nil {
		t.Fatalf("first connect: %v", err)
	}
	if _, err := target.Connect(t.Context(), ""); err != nil {
		t.Fatalf("second connect: %v", err)
	}
	cache.Close(t.Context())
	if got := accepts() - before; got != 1 {
		t.Errorf("reused cache logged %d accepted logins, want 1", got)
	}

	before = accepts()
	fresh := connection.NewCache(cfg)
	if _, err := fresh.For(host).Connect(t.Context(), ""); err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	fresh.Close(t.Context())
	if got := accepts() - before; got != 1 {
		t.Errorf("fresh cache logged %d accepted logins, want 1", got)
	}
}

// privateKeyFiles are the conventional basenames of an unencrypted SSH
// private key - host keys sshd would load and the client key a user might
// mistakenly bake in. Searching for these names, rather than grepping file
// contents, avoids false positives from PEM-handling strings compiled into
// openssl/openssh binaries themselves.
var privateKeyFiles = map[string]bool{
	"id_ed25519": true, "id_rsa": true, "id_ecdsa": true, "id_dsa": true,
	"ssh_host_ed25519_key": true, "ssh_host_rsa_key": true,
	"ssh_host_ecdsa_key": true, "ssh_host_dsa_key": true,
}

// TestImageHasNoPrivateKey proves the built image carries no client or
// host private key in any layer: entrypoint.sh generates the host key and
// writes the client's public half only once the container is running.
func TestImageHasNoPrivateKey(t *testing.T) {
	env := loadSuiteEnv(t)
	id, err := docker("create", env.Image, "true")
	if err != nil {
		t.Fatal(err)
	}
	defer docker("rm", "-f", id)

	cmd := exec.Command("docker", "export", id)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(bytes.NewReader(out))
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if name := path.Base(hdr.Name); privateKeyFiles[name] {
			t.Fatalf("image %s bakes in a private key at %s", env.Image, hdr.Name)
		}
	}
}

// TestPartialStartupCleanup proves that when one container in a batch
// fails to start, every container already started in that batch is rolled
// back rather than left running.
func TestPartialStartupCleanup(t *testing.T) {
	env := loadSuiteEnv(t)
	before, err := runningGearTestContainers()
	if err != nil {
		t.Fatal(err)
	}

	specs := []roleImage{
		{role: "rollback-good", image: env.Image},
		{role: "rollback-bad", image: "gear-integration-test/does-not-exist"},
	}
	if _, err := startTargets("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA test", specs); err == nil {
		t.Fatal("startTargets with a nonexistent image succeeded, want a startup failure")
	}

	after, err := runningGearTestContainers()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(before, after) {
		t.Fatalf("containers after a failed batch = %v, want unchanged from %v", after, before)
	}
}

func runningGearTestContainers() ([]string, error) {
	out, err := docker("ps", "-aq", "--filter", "label=gear-integration-test=1")
	if err != nil {
		return nil, err
	}
	if out == "" {
		return nil, nil
	}
	ids := strings.Split(out, "\n")
	slices.Sort(ids)
	return ids, nil
}

func dockerLogs(id string) (string, error) {
	cmd := exec.Command("docker", "logs", id)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("docker logs %s: %w", id, err)
	}
	return string(out), nil
}
