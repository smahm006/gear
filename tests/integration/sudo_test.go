//go:build integration

package integration_test

import (
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/cli"
)

// runSudoPlaybook runs testdata/sudo.yml against web01 and reports each
// task's trimmed stdout, keyed by task name - whoami's real remote
// identity under each precedence tier, and the marker file's real owner.
func runSudoPlaybook(t *testing.T, cfg *cli.Config, hosts, marker string, args ...string) map[string]string {
	t.Helper()
	all := append([]string{"--extra-vars", "marker=" + marker}, args...)
	got := runPlay(t, cfg, hosts, "testdata/sudo.yml", all...)
	out := make(map[string]string, len(got.results))
	for _, r := range got.results {
		out[r.Task] = strings.TrimSpace(r.Stdout)
	}
	return out
}

// TestSudoCLIEscalatesDisablesAndRestores proves D11's CLI tier end to
// end: a task with no with.sudo inherits --sudo, with.sudo: false cancels
// it for exactly that task, and the very next ordinary task is back to
// inheriting it - no leftover override from the previous task.
func TestSudoCLIEscalatesDisablesAndRestores(t *testing.T) {
	env := loadSuiteEnv(t)
	web01 := env.find(t, "web01")
	host, port, err := net.SplitHostPort(web01.Addr)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &cli.Config{SSHUser: "gear", SSHPort: port, SSHKeyPath: env.KeyPath, KnownHostsPath: env.KnownHosts}
	marker := "/home/gear/web01/cli-marker"
	hosts := fmt.Sprintf("targets:\n  env: {MARKER: %q}\n  hosts: [%q]\n", marker, host)

	out := runSudoPlaybook(t, cfg, hosts, marker, "--sudo", "root")
	if out["default"] != "root" {
		t.Errorf("default task whoami = %q, want root - --sudo must apply with no with.sudo", out["default"])
	}
	if out["disabled"] != "gear" {
		t.Errorf("disabled task whoami = %q, want gear - with.sudo: false must cancel --sudo", out["disabled"])
	}
	if out["restored"] != "root" {
		t.Errorf("restored task whoami = %q, want root - the next task must not inherit the disabled task's override", out["restored"])
	}
	if out["owner"] != "root" {
		t.Errorf("marker owner reported by Gear's own task = %q, want root", out["owner"])
	}
	real, err := docker("exec", web01.ID, "stat", "-c", "%U", marker)
	if err != nil {
		t.Fatal(err)
	}
	if real != "root" {
		t.Errorf("marker owner independently read from the container = %q, want root", real)
	}
}

// TestSudoInventoryFallbackBelowPlayAboveCLI proves gear_sudo's place in
// D11's order: it wins over --sudo with no play or task override, and a
// task's with.sudo: false still cancels it.
func TestSudoInventoryFallbackBelowPlayAboveCLI(t *testing.T) {
	env := loadSuiteEnv(t)
	web01 := env.find(t, "web01")
	host, port, err := net.SplitHostPort(web01.Addr)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &cli.Config{SSHUser: "gear", SSHPort: port, SSHKeyPath: env.KeyPath, KnownHostsPath: env.KnownHosts}
	marker := "/home/gear/web01/inventory-marker"
	hosts := fmt.Sprintf("targets:\n  env: {MARKER: %q}\n  hosts:\n    %q:\n      vars: {gear_sudo: root}\n", marker, host)

	// A real but unprivileged --sudo value proves the inventory tier
	// actually wins the comparison rather than both happening to agree.
	out := runSudoPlaybook(t, cfg, hosts, marker, "--sudo", "gear")
	if out["default"] != "root" {
		t.Errorf("default task whoami = %q, want root - gear_sudo must win over --sudo", out["default"])
	}
	if out["disabled"] != "gear" {
		t.Errorf("disabled task whoami = %q, want gear - with.sudo: false must cancel gear_sudo too", out["disabled"])
	}
	real, err := docker("exec", web01.ID, "stat", "-c", "%U", marker)
	if err != nil {
		t.Fatal(err)
	}
	if real != "root" {
		t.Errorf("marker owner independently read from the container = %q, want root", real)
	}
}
