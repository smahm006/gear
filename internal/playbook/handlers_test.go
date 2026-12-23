// handlers_test.go proves D3-D5's load-time guarantees through the real
// Playbook.Load/Run path: missing handlers_files fail before any host is
// touched, an unused subscriber is valid, and two invocations of the same
// role keep their own private handlers isolated from each other.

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

// buildRunStateWithSink mirrors buildRunState, additionally subscribing
// sink before any event can be published - Bus.Subscribe after
// NewRunState's own delivery goroutine has already started would race.
func buildRunStateWithSink(t *testing.T, playbookPath string, sink events.Sink) *state.RunState {
	t.Helper()
	inventoryPath := filepath.Join(t.TempDir(), "inventory.yml")
	inventoryYAML := "web:\n  hosts:\n    local:\n      vars:\n        gear_connection: local\n"
	if err := os.WriteFile(inventoryPath, []byte(inventoryYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	inv := inventory.NewInventory()
	if err := inv.Load(inventoryPath); err != nil {
		t.Fatalf("Inventory.Load: %v", err)
	}
	flags := &cli.Flags{PlaybookPath: playbookPath, Forks: 4}
	rs := state.NewRunState(flags, &cli.Config{}, inv, sink)
	t.Cleanup(rs.Stop)
	return rs
}

type collectSink struct{ events []events.Event }

func (s *collectSink) Handle(env events.Envelope) { s.events = append(s.events, env.Event) }

func (s *collectSink) echoMessages() []string {
	var out []string
	for _, e := range s.events {
		if echo, ok := e.(events.TaskEcho); ok {
			out = append(out, echo.Message)
		}
	}
	return out
}

func TestPlaybookLoadMissingHandlersFileIsError(t *testing.T) {
	base := t.TempDir()
	path := filepath.Join(base, "site.yml")
	play := "- groups: [web]\n  handlers_files: [missing.yml]\n"
	if err := os.WriteFile(path, []byte(play), 0o600); err != nil {
		t.Fatal(err)
	}
	rs := buildRunState(t, path)
	var p Playbook
	if err := p.Load(rs.ParsedFlags, &cli.Config{}, rs.Inventory); err == nil {
		t.Fatal("expected Load to fail for a missing handlers_files entry")
	}
}

func TestPlaybookUnusedSubscriberIsValid(t *testing.T) {
	base := t.TempDir()
	path := filepath.Join(base, "site.yml")
	play := "- groups: [web]\n" +
		"  handlers:\n" +
		"    - !echo {name: unused, msg: never, with: {subscribe: never fired}}\n" +
		"  pre:\n" +
		"    - !echo {name: hello, msg: hi}\n"
	if err := os.WriteFile(path, []byte(play), 0o600); err != nil {
		t.Fatal(err)
	}
	rs := buildRunState(t, path)
	var p Playbook
	if err := p.Load(rs.ParsedFlags, &cli.Config{}, rs.Inventory); err != nil {
		t.Fatalf("Playbook.Load: %v", err)
	}
	if err := p.Run(t.Context(), rs); err != nil {
		t.Fatalf("Playbook.Run: %v", err)
	}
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

func TestRepeatedRoleInvocationsKeepPrivateHandlersIsolated(t *testing.T) {
	base := t.TempDir()
	writeRoleWithPrivateHandler(t, base, "svc")
	path := filepath.Join(base, "site.yml")
	play := "- groups: [web]\n" +
		"  roles:\n" +
		"    - {role: svc, vars: {site: a}}\n" +
		"    - {role: svc, vars: {site: b}}\n"
	if err := os.WriteFile(path, []byte(play), 0o600); err != nil {
		t.Fatal(err)
	}
	sink := &collectSink{}
	rs := buildRunStateWithSink(t, path, sink)
	var p Playbook
	if err := p.Load(rs.ParsedFlags, &cli.Config{}, rs.Inventory); err != nil {
		t.Fatalf("Playbook.Load: %v", err)
	}
	if err := p.Run(t.Context(), rs); err != nil {
		t.Fatalf("Playbook.Run: %v", err)
	}
	rs.Stop()

	got := sink.echoMessages()
	want := map[string]int{"restarted for a": 0, "restarted for b": 0}
	for _, msg := range got {
		want[msg]++
	}
	if want["restarted for a"] != 1 || want["restarted for b"] != 1 {
		t.Fatalf("handler messages = %v, want exactly one for each invocation, no cross-invocation delivery", got)
	}
}
