//go:build integration

package integration_test

import (
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/cli"
)

// TestFactsGathersRealDebianValues proves !facts against a real Debian 13
// container: central read-only commands, release text parsed as data, and
// the result published under gear_facts - not a synthetic fixture.
func TestFactsGathersRealDebianValues(t *testing.T) {
	env := loadSuiteEnv(t)
	web01 := env.find(t, "web01")
	host, port, err := net.SplitHostPort(web01.Addr)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &cli.Config{SSHUser: "gear", SSHPort: port, SSHKeyPath: env.KeyPath, KnownHostsPath: env.KnownHosts}
	hosts := fmt.Sprintf("targets:\n  hosts: [%q]\n", host)

	got := runPlay(t, cfg, hosts, "testdata/facts.yml")
	if len(got.results) != 2 {
		t.Fatalf("results = %+v, want gather and report", got.results)
	}
	report := got.results[1]
	fields := strings.Split(strings.TrimSpace(report.Stdout), "|")
	if len(fields) != 7 {
		t.Fatalf("report stdout = %q, want 7 pipe-separated fields", report.Stdout)
	}
	osType, flavor, family, release, major, arch, hostname := fields[0], fields[1], fields[2], fields[3], fields[4], fields[5], fields[6]

	if osType != "linux" {
		t.Errorf("os_type = %q, want linux", osType)
	}
	if flavor != "debian" {
		t.Errorf("os_flavor = %q, want debian", flavor)
	}
	if family != "debian" {
		t.Errorf("os_family = %q, want debian", family)
	}
	if release != "13" {
		t.Errorf("os_release = %q, want 13", release)
	}
	if major != "13" {
		t.Errorf("os_release_major = %q, want 13", major)
	}
	if arch == "" {
		t.Error("arch is empty, want the container's real architecture")
	}
	if hostname != "web01" {
		t.Errorf("hostname = %q, want web01 - the container's own hostname", hostname)
	}
}
