//go:build integration

package integration_test

import (
	"fmt"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/inventory"
)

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
		got := runPlay(t, cfg, hosts, "testdata/converge.yml", "--extra-vars", "marker="+path)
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

func TestDistinctIdentities(t *testing.T) {
	env := loadSuiteEnv(t)
	cfg := &cli.Config{SSHUser: "gear", SSHKeyPath: env.KeyPath, KnownHostsPath: env.KnownHosts}
	var hosts strings.Builder
	hosts.WriteString("targets:\n  hosts:\n")
	keys := make(map[string]string)
	want := make(map[string]string)
	for _, role := range []string{"web01", "web02", "controller"} {
		tgt := env.find(t, role)
		fields := strings.Fields(tgt.HostKey)
		if len(fields) < 2 {
			t.Fatalf("malformed host key for %s", role)
		}
		key := fields[1] // Ignore the per-host key comment.
		if other, ok := keys[key]; ok {
			t.Errorf("%s and %s share a host key", role, other)
		}
		keys[key] = role
		want[role] = role
		host, port, err := net.SplitHostPort(tgt.Addr)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&hosts, "    %s:\n      vars: {gear_ssh_hostname: %q, gear_ssh_port: %q}\n", role, host, port)
	}
	got := runPlay(t, cfg, hosts.String(), "testdata/whoami.yml")
	names := make(map[string]string)
	for _, r := range got.results {
		names[r.Host] = strings.TrimSpace(r.Stdout)
	}
	if !maps.Equal(names, want) {
		t.Errorf("hostnames = %v, want %v", names, want)
	}
}

func TestWrongHostKeyRejected(t *testing.T) {
	env := loadSuiteEnv(t)
	web01, web02 := env.find(t, "web01"), env.find(t, "web02")
	h2, p2, err := net.SplitHostPort(web02.Addr)
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	mismatched := filepath.Join(dir, "known_hosts")
	line := fmt.Sprintf("[%s]:%s %s\n", h2, p2, web01.HostKey)
	if err := os.WriteFile(mismatched, []byte(line), 0600); err != nil {
		t.Fatal(err)
	}

	cfg := &cli.Config{SSHUser: "gear", SSHKeyPath: env.KeyPath, KnownHostsPath: mismatched}
	host := hostFor(t, web02)
	err = connection.NewSSH(host, cfg).Connect(t.Context())
	if err == nil || !strings.Contains(err.Error(), "mismatch") {
		t.Fatalf("Connect with web01's pinned key against web02 = %v, want a host key mismatch", err)
	}
}

func TestInvalidCredentialsRejected(t *testing.T) {
	env := loadSuiteEnv(t)
	web01 := env.find(t, "web01")

	stranger_key, _, err := generateClientKey(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	cfg := &cli.Config{SSHUser: "gear", SSHKeyPath: stranger_key, KnownHostsPath: env.KnownHosts}
	host := hostFor(t, web01)
	err = connection.NewSSH(host, cfg).Connect(t.Context())
	if err == nil || !strings.Contains(err.Error(), "unable to authenticate") {
		t.Fatalf("Connect with an unauthorized key = %v, want authentication failure", err)
	}
}

func TestConnectionReuseAndReconnect(t *testing.T) {
	env := loadSuiteEnv(t)
	web01 := env.find(t, "web01")
	cfg := &cli.Config{SSHUser: "gear", SSHKeyPath: env.KeyPath, KnownHostsPath: env.KnownHosts}
	host := hostFor(t, web01)

	accepts := func() int {
		t.Helper()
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

func TestPartialStartupCleanup(t *testing.T) {
	env := loadSuiteEnv(t)
	before, err := suiteContainers(env.Label)
	if err != nil {
		t.Fatal(err)
	}

	specs := []roleImage{
		{role: "rollback-good", image: env.Image},
		{role: "rollback-bad", image: "gear-integration-test/does-not-exist"},
	}
	if _, err := startTargets(env.Label, "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA test", specs); err == nil {
		t.Fatal("startTargets with a nonexistent image succeeded, want a startup failure")
	}

	after, err := suiteContainers(env.Label)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(before)
	slices.Sort(after)
	if !slices.Equal(before, after) {
		t.Fatalf("containers after a failed batch = %v, want unchanged from %v", after, before)
	}
}

func dockerLogs(id string) (string, error) {
	cmd := exec.Command("docker", "logs", id)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("docker logs %s: %w", id, err)
	}
	return string(out), nil
}
