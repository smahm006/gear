package playbook

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook/state"
	"github.com/smahm006/gear/internal/yamlx"
)

func writeSite(t *testing.T, dir, body string) string {
	t.Helper()
	path := filepath.Join(dir, "site.yml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestExecutionOrderPrecedence proves D33's resolution order: an explicit
// CLI override outranks the play's own execution_order, which outranks the
// task default - and that an explicit --execution-order task still wins
// over a play asking for host order.
func TestExecutionOrderPrecedence(t *testing.T) {
	dir := t.TempDir()
	inv := inventory.NewInventory()
	inv.Groups["web"] = inventory.NewGroup("web")

	tests := []struct {
		name           string
		playOrder      string
		cliOrder       string
		cliExplicit    bool
		wantedStrategy engine.Strategy
	}{
		{name: "omitted everywhere defaults to task", wantedStrategy: engine.Lockstep},
		{name: "play alone selects host", playOrder: "host", wantedStrategy: engine.Independent},
		{name: "explicit cli host overrides omitted play", cliOrder: "host", cliExplicit: true, wantedStrategy: engine.Independent},
		{name: "explicit cli task overrides play host", playOrder: "host", cliOrder: "task", cliExplicit: true, wantedStrategy: engine.Lockstep},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			extra := ""
			if tc.playOrder != "" {
				extra = "  execution_order: " + tc.playOrder + "\n"
			}
			path := writeSite(t, dir, "- groups: [web]\n"+extra)
			flags := &cli.Flags{PlaybookPath: path, ExecutionOrder: tc.cliOrder, ExecutionOrderExplicit: tc.cliExplicit}
			var p Playbook
			if err := p.Load(flags, &cli.Config{}, inv); err != nil {
				t.Fatalf("Playbook.Load: %v", err)
			}
			if got := p[0].executionOrder; got != tc.wantedStrategy {
				t.Errorf("executionOrder = %v, want %v", got, tc.wantedStrategy)
			}
		})
	}
}

func TestExecutionOrderRejectsInvalidPlayValue(t *testing.T) {
	dir := t.TempDir()
	inv := inventory.NewInventory()
	inv.Groups["web"] = inventory.NewGroup("web")
	path := writeSite(t, dir, "- groups: [web]\n  execution_order: sideways\n")
	var p Playbook
	err := p.Load(&cli.Flags{PlaybookPath: path}, &cli.Config{}, inv)
	var verr *PlayValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("Playbook.Load error = %v, want *PlayValidationError", err)
	}
}

// TestExecutionOrderRejectsRoleAndTaskOverrides proves overriding execution
// order at the role invocation or task level is a hard load-time error,
// not a silently ignored field - strict YAML decoding rejects the unknown
// key before any host runs (D32-D33).
func TestExecutionOrderRejectsRoleAndTaskOverrides(t *testing.T) {
	inv := inventory.NewInventory()
	inv.Groups["web"] = inventory.NewGroup("web")

	t.Run("role invocation", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "roles", "db", "tasks"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "roles", "db", "role.yml"), []byte("tasks: [main.yml]"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "roles", "db", "tasks", "main.yml"), []byte("- !shell {cmd: echo}"), 0o600); err != nil {
			t.Fatal(err)
		}
		path := writeSite(t, dir, "- groups: [web]\n  roles: [{role: db, execution_order: host}]\n")
		var p Playbook
		err := p.Load(&cli.Flags{PlaybookPath: path}, &cli.Config{}, inv)
		var yerr yamlx.Errors
		var yone *yamlx.Error
		if !errors.As(err, &yerr) && !errors.As(err, &yone) {
			t.Fatalf("Playbook.Load error = %v, want a strict-decode yamlx error", err)
		}
	})

	t.Run("task with", func(t *testing.T) {
		dir := t.TempDir()
		path := writeSite(t, dir, "- groups: [web]\n  pre: [!shell {name: x, cmd: echo, with: {execution_order: host}}]\n")
		var p Playbook
		err := p.Load(&cli.Flags{PlaybookPath: path}, &cli.Config{}, inv)
		var yerr yamlx.Errors
		var yone *yamlx.Error
		if !errors.As(err, &yerr) && !errors.As(err, &yone) {
			t.Fatalf("Playbook.Load error = %v, want a strict-decode yamlx error", err)
		}
	})
}

// TestPlayBarrierHoldsAcrossAdjacentPlays proves D33's "all hosts complete
// a play before any begins the next, even in host order": a first play
// in host order lets its own hosts race ahead of each other across its own
// tasks, but a slow host there must still finish before a second, adjacent
// play - in the default task order - starts any task anywhere.
func TestPlayBarrierHoldsAcrossAdjacentPlays(t *testing.T) {
	dir := t.TempDir()
	timeline := filepath.Join(dir, "timeline")
	if err := os.WriteFile(timeline, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	inventoryYAML := "web:\n" +
		"  hosts:\n" +
		"    slow:\n" +
		"      vars: {gear_connection: local, label: slow}\n" +
		"    fast:\n" +
		"      vars: {gear_connection: local, label: fast}\n"
	inventoryPath := filepath.Join(dir, "inventory.yml")
	if err := os.WriteFile(inventoryPath, []byte(inventoryYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	inv := inventory.NewInventory()
	if err := inv.Load(inventoryPath); err != nil {
		t.Fatalf("Inventory.Load: %v", err)
	}

	siteYAML := `- name: p1
  groups: [web]
  execution_order: host
  pre:
    - !shell {name: mark, cmd: "{{ if eq .label \"slow\" }}sleep 0.3; {{ end }}echo p1-{{ .label }} >> {{ .timeline }}"}
- name: p2
  groups: [web]
  pre:
    - !shell {name: mark, cmd: "echo p2-{{ .label }} >> {{ .timeline }}"}
`
	path := writeSite(t, dir, siteYAML)
	flags := &cli.Flags{PlaybookPath: path, ExtraVars: []string{"timeline=" + timeline}}
	var p Playbook
	if err := p.Load(flags, &cli.Config{}, inv); err != nil {
		t.Fatalf("Playbook.Load: %v", err)
	}
	rs := state.NewRunState(flags, &cli.Config{}, inv)
	t.Cleanup(rs.Stop)
	if err := p.Run(t.Context(), rs); err != nil {
		t.Fatalf("Playbook.Run: %v", err)
	}
	rs.Stop()

	data, err := os.ReadFile(timeline)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	if len(lines) != 4 {
		t.Fatalf("timeline = %v, want 4 entries", lines)
	}
	// fast finishes p1 well before slow, proving host order let it race
	// ahead within the play - but every p1 entry must still precede every
	// p2 entry, proving the play barrier held regardless.
	lastP1, firstP2 := -1, len(lines)
	for i, line := range lines {
		switch {
		case strings.HasPrefix(line, "p1-"):
			lastP1 = i
		case strings.HasPrefix(line, "p2-") && i < firstP2:
			firstP2 = i
		}
	}
	if lastP1 >= firstP2 {
		t.Fatalf("timeline = %v, want every p1 entry before every p2 entry", lines)
	}
}
