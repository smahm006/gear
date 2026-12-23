//go:build integration

package integration_test

import (
	"fmt"
	"net"
	"strings"
	"testing"
)

const shared = "controller"

// coordination extends the module fixture with a shared target, recorded
// as the host variable "shared" on every host.
type coordination struct {
	fixture
}

func forBothOrdersShared(t *testing.T, scenario func(t *testing.T, c coordination)) {
	t.Helper()
	forBothOrders(t, func(t *testing.T, f fixture) { scenario(t, newCoordination(t, f)) })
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

// stdout is the trimmed output of a saved shell result, or "" without one.
func stdout(result any) string {
	fields, _ := result.(map[string]any)
	out, _ := fields["out"].(string)
	return strings.TrimSpace(out)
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
