package playbook

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook/state"
)

// writePlaybookFile writes a private file under dir and returns its path.
func writePlaybookFile(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// buildRunState wires a single local host under group "web". Sinks subscribe at
// construction because Bus.Subscribe would race with delivery afterwards.
func buildRunState(t *testing.T, playbookPath string, sinks ...events.Sink) *state.RunState {
	t.Helper()
	inventoryYAML := "web:\n  hosts:\n    local:\n      vars:\n        gear_connection: local\n"
	inventoryPath := writePlaybookFile(t, t.TempDir(), "inventory.yml", inventoryYAML)
	inv := inventory.NewInventory()
	if err := inv.Load(inventoryPath); err != nil {
		t.Fatalf("Inventory.Load: %v", err)
	}
	flags := &cli.Flags{PlaybookPath: playbookPath, Forks: 4}
	rs := state.NewRunState(flags, &cli.Config{}, inv, sinks...)
	t.Cleanup(rs.Stop)
	return rs
}

// writeRoleWithPrivateHandler drops a role at <base>/roles/<name> whose
// one task notifies "restart" and whose one private handler subscribes to
// it, rendering {{.site}} into its message so a test can tell which
// invocation's handler actually ran.
func writeRoleWithPrivateHandler(t *testing.T, base, name string) {
	t.Helper()
	dir := filepath.Join(base, "roles", name)
	if err := os.MkdirAll(filepath.Join(dir, "tasks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "handlers"), 0o755); err != nil {
		t.Fatal(err)
	}
	roleYAML := "name: " + name + "\ntasks: [configure.yml]\nhandlers: [main.yml]\n"
	if err := os.WriteFile(filepath.Join(dir, "role.yml"), []byte(roleYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	task := "- !shell {name: configure, cmd: \"true\", and: {notify: restart}}\n"
	if err := os.WriteFile(filepath.Join(dir, "tasks", "configure.yml"), []byte(task), 0o644); err != nil {
		t.Fatal(err)
	}
	handler := "- !echo {name: restart handler, msg: \"restarted for {{.site}}\", with: {subscribe: restart}}\n"
	if err := os.WriteFile(filepath.Join(dir, "handlers", "main.yml"), []byte(handler), 0o644); err != nil {
		t.Fatal(err)
	}
}
