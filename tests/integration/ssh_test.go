//go:build integration

package integration_test

import (
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook"
	"github.com/smahm006/gear/internal/playbook/state"
)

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
	id, _ := os.LookupEnv("GEAR_TEST_CONTAINER")
	run := func(args ...string) string {
		t.Helper()
		out, err := docker(args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	addr := run("port", id, "22/tcp")
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	key := filepath.Join(dir, "id_ed25519")
	run("cp", id+":/home/gear/.ssh/id_ed25519", key)
	known := filepath.Join(dir, "known_hosts")
	public := run("exec", id, "cat", "/etc/ssh/ssh_host_ed25519_key.pub")
	if err := os.WriteFile(known, []byte("["+host+"]:"+port+" "+public+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := &cli.Config{SSHUser: "gear", SSHPort: port, SSHKeyPath: key, KnownHostsPath: known}
	const path = "/home/gear/marker"
	hosts := fmt.Sprintf("targets:\n  env:\n    MARKER: %q\n  hosts: [%q]\n", path, host)

	for i, changed := range []int{1, 0, 1} {
		if i == 2 {
			run("exec", id, "chmod", "0600", path)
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
