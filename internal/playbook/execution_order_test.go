package playbook

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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

func TestExecutionOrderPrecedence(t *testing.T) {
	dir := t.TempDir()
	inv := inventory.NewInventory()
	inv.Groups["web"] = inventory.NewGroup("web")

	tests := []struct {
		name           string
		playOrder      string
		cliOrder       string
		wantedStrategy engine.Strategy
	}{
		{name: "omitted everywhere defaults to task", wantedStrategy: engine.TaskOrder},
		{name: "play alone selects host", playOrder: "host", wantedStrategy: engine.HostOrder},
		{name: "explicit cli host overrides omitted play", cliOrder: "host", wantedStrategy: engine.HostOrder},
		{name: "explicit cli task overrides play host", playOrder: "host", cliOrder: "task", wantedStrategy: engine.TaskOrder},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			extra := ""
			if tc.playOrder != "" {
				extra = "  execution_order: " + tc.playOrder + "\n"
			}
			path := writeSite(t, dir, "- groups: [web]\n"+extra)
			flags := &cli.Flags{PlaybookPath: path, ExecutionOrder: tc.cliOrder}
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
	for _, value := range []string{"sideways", "independent", "lockstep", `""`, "null", "[host]"} {
		path := writeSite(t, dir, "- groups: [web]\n  execution_order: "+value+"\n")
		for _, override := range []string{"", "task"} {
			var p Playbook
			err := p.Load(&cli.Flags{PlaybookPath: path, ExecutionOrder: override}, &cli.Config{}, inv)
			var verr *PlayValidationError
			if !errors.As(err, &verr) {
				t.Errorf("Load(order=%s, override=%q) = %v, want *PlayValidationError", value, override, err)
			}
		}
	}
}

func TestExecutionOrderRejectsRoleAndTaskOverrides(t *testing.T) {
	inv := inventory.NewInventory()
	inv.Groups["web"] = inventory.NewGroup("web")

	for _, tc := range []struct{ name, body string }{
		{name: "role invocation", body: "roles: [{role: db, execution_order: host}]"},
		{name: "task with", body: "pre: [!shell {cmd: echo, with: {execution_order: host}}]"},
		{name: "task", body: "pre: [!shell {cmd: echo, execution_order: host}]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeSite(t, t.TempDir(), "- groups: [web]\n  "+tc.body+"\n")
			var p Playbook
			err := p.Load(&cli.Flags{PlaybookPath: path}, &cli.Config{}, inv)
			var yerr yamlx.Errors
			var yone *yamlx.Error
			if (!errors.As(err, &yerr) && !errors.As(err, &yone)) || !strings.Contains(err.Error(), "execution_order") {
				t.Fatalf("Load(%s) = %v, want strict decoding error for execution_order", tc.body, err)
			}
		})
	}
}

func TestPlayBarrierHoldsAcrossAdjacentPlays(t *testing.T) {
	for _, order := range []string{"task", "host"} {
		t.Run(order, func(t *testing.T) {
			testPlayBarrier(t, order)
		})
	}
}

func testPlayBarrier(t *testing.T, order string) {
	t.Helper()
	dir := t.TempDir()
	timeline := filepath.Join(dir, "timeline")
	hosts := fmt.Sprintf(`web:
  env: {TIMELINE: %q}
  hosts:
    slow:
      vars: {gear_connection: local, label: slow}
    fast:
      vars: {gear_connection: local, label: fast}
`, timeline)
	path := filepath.Join(dir, "inventory.yml")
	if err := os.WriteFile(path, []byte(hosts), 0600); err != nil {
		t.Fatal(err)
	}
	inv := inventory.NewInventory()
	if err := inv.Load(path); err != nil {
		t.Fatal(err)
	}

	site := fmt.Sprintf(`- groups: [web]
  execution_order: %s
  pre:
    - !shell
      cmd: '{{ if eq .label "slow" }}sleep 0.1; {{ end }}echo p1-{{ .label }} >> "$TIMELINE"'
- groups: [web]
  pre:
    - !shell
      cmd: 'echo p2-{{ .label }} >> "$TIMELINE"'
`, order)
	flags := &cli.Flags{PlaybookPath: writeSite(t, dir, site), Forks: 2}
	var p Playbook
	if err := p.Load(flags, &cli.Config{}, inv); err != nil {
		t.Fatal(err)
	}
	if p[0].executionOrder.String() != order || p[1].executionOrder != engine.TaskOrder {
		t.Fatalf("orders = %v, %v, want %s, task", p[0].executionOrder, p[1].executionOrder, order)
	}
	rs := state.NewRunState(flags, &cli.Config{}, inv)
	defer rs.Stop()
	if err := p.Run(t.Context(), rs); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(timeline)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Fields(string(data))
	if len(lines) != 4 {
		t.Fatalf("timeline = %v, want 4 entries", lines)
	}
	slices.Sort(lines[:2])
	slices.Sort(lines[2:])
	if !slices.Equal(lines, []string{"p1-fast", "p1-slow", "p2-fast", "p2-slow"}) {
		t.Errorf("timeline = %s, want both hosts to finish p1 before p2", data)
	}
}
