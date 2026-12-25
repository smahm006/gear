//go:build integration

package integration_test

import (
	"crypto/rand"
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/events"
)

func TestSudoPrecedence(t *testing.T) {
	env := loadSuiteEnv(t)
	cfg := &cli.Config{SSHUser: "gear", SSHKeyPath: env.KeyPath, KnownHostsPath: env.KnownHosts}
	f := fixture{env: env}
	// daemon cannot write below /home/gear.
	marker := "/tmp/" + rand.Text()
	// web01 takes --sudo, web02's gear_sudo must win over it.
	users := map[string]string{"web01": "daemon", "web02": "root"}
	inventory_vars := map[string]string{"web02": ", gear_sudo: root"}
	var hosts strings.Builder
	fmt.Fprintf(&hosts, "targets:\n  env: {MARKER: %q}\n  hosts:\n", marker)
	for _, role := range sources {
		host, port, err := net.SplitHostPort(env.find(t, role).Addr)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&hosts, "    %s:\n      vars: {gear_ssh_hostname: %q, gear_ssh_port: %q%s}\n", role, host, port, inventory_vars[role])
		t.Cleanup(func() { f.exec(t, role, "rm", "-f", marker) })
	}

	got := runPlay(t, cfg, hosts.String(), "testdata/sudo/test_sudo_precedence.yaml", "--sudo", "daemon")

	for _, role := range sources {
		user := users[role]
		for task, want := range map[string]string{"default": user, "disabled": "gear", "restored": user, "owner": user} {
			if out := strings.TrimSpace(one[events.TaskStatus](t, got, role, task).Stdout); out != want {
				t.Errorf("%s %s = %q, want %q", role, task, out, want)
			}
		}
		if owner := f.exec(t, role, "stat", "-c", "%U", marker); owner != user {
			t.Errorf("%s marker owner read from the container = %q, want %q", role, owner, user)
		}
	}
}
