package state

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/smahm006/gear/internal/inventory"
)

func writeInventory(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "inventory.yml")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatalf("writeInventory: %v", err)
	}
	return path
}

// TestRunStatusWarningsDeterministic guards TICKET-016: NewRunStatus used to
// accumulate Warnings by ranging the hosts map and, within each host, by
// ranging the overlapping variable maps - both map iterations, so repeated
// runs over the same inventory could publish the same duplicate-tier
// notices in a different order every time.
func TestRunStatusWarningsDeterministic(t *testing.T) {
	yaml := `
servers:
  vars:
    a: group-a
    b: group-b
    c: group-c
  hosts:
    host-a:
      vars:
        a: host-a-a
        b: host-a-b
        c: host-a-c
    host-b:
      vars:
        a: host-b-a
        b: host-b-b
        c: host-b-c
    host-c:
      vars:
        a: host-c-a
        b: host-c-b
        c: host-c-c
`
	inv := inventory.NewInventory()
	if err := inv.Load(writeInventory(t, yaml)); err != nil {
		t.Fatalf("Inventory.Load: %v", err)
	}

	playVars := map[string]interface{}{"a": "play-a", "b": "play-b", "c": "play-c"}
	extraVars := map[string]interface{}{"a": "extra-a", "b": "extra-b", "c": "extra-c"}

	var first []inventory.DuplicateVarWarning
	for i := 0; i < 100; i++ {
		status := NewRunStatus(inv.Hosts, inventory.PlayVars{Inline: playVars, Extra: extraVars}, nil)
		if i == 0 {
			first = status.Warnings
			if len(first) == 0 {
				t.Fatal("expected duplicate-tier warnings, got none")
			}
			continue
		}
		if !slices.Equal(first, status.Warnings) {
			t.Fatalf("run %d: Warnings = %v, want %v (same as run 0)", i, status.Warnings, first)
		}
	}
}
