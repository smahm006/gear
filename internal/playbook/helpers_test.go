package playbook

import (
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
	"github.com/smahm006/gear/internal/secrets"
)

// testPlayBarrier runs two adjacent plays, the first in the given order, and
// checks that every host finishes the first play before the second starts.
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
	path := writePlaybookFile(t, dir, "inventory.yml", hosts)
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
	flags := &cli.Flags{PlaybookPath: writePlaybookFile(t, dir, "site.yml", site), Forks: 2}
	var p Playbook
	if err := p.Load(flags, &cli.Config{}, inv); err != nil {
		t.Fatal(err)
	}

	if p[0].executionOrder.String() != order || p[1].executionOrder != engine.TaskOrder {
		t.Fatalf("orders = %v, %v, want %s, task", p[0].executionOrder, p[1].executionOrder, order)
	}
	rs := state.NewRunState(flags, &cli.Config{}, inv, secrets.NewRegistry())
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
