package state

import (
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/secrets"
	"github.com/smahm006/gear/internal/variables"
)

func TestRunStatusWarnings(t *testing.T) {
	t.Run("stable order", func(t *testing.T) {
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
		path := filepath.Join(t.TempDir(), "inventory.yml")
		if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
			t.Fatal(err)
		}
		inv := inventory.NewInventory()
		if err := inv.Load(path); err != nil {
			t.Fatalf("Inventory.Load: %v", err)
		}

		playVars := map[string]interface{}{"a": "play-a", "b": "play-b", "c": "play-c"}
		extraVars := map[string]interface{}{"a": "extra-a", "b": "extra-b", "c": "extra-c"}

		var first []variables.DuplicateWarning
		for i := 0; i < 100; i++ {
			status := NewRunStatus(inv.Hosts, variables.Sources{Inline: playVars, Extra: extraVars}, nil)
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
	})
}

func TestRunStateIsolation(t *testing.T) {
	newRun := func(t *testing.T) *RunState {
		t.Helper()
		inv := inventory.NewInventory()
		for _, name := range []string{"a", "b", "c"} {
			inv.Hosts[name] = inventory.NewHost(name)
		}
		rs := NewRunState(&cli.Flags{}, &cli.Config{}, inv, secrets.NewRegistry())
		t.Cleanup(rs.Stop)
		return rs
	}

	t.Run("failures reset", func(t *testing.T) {
		rs := newRun(t)
		rs.Runtime["a"]["trail"] = "from-play-one"

		hosts := map[string]*inventory.Host{"a": rs.Inventory.Hosts["a"]}
		status1 := NewRunStatus(hosts, variables.Sources{}, rs.Runtime)
		status1.FailedHosts["a"] = hosts["a"]

		status2 := NewRunStatus(hosts, variables.Sources{}, rs.Runtime)

		if len(status2.FailedHosts) != 0 {
			t.Errorf("new play's FailedHosts = %v, want empty - failure state must not leak across plays", status2.FailedHosts)
		}
		if status2.HostVariables["a"]["trail"] != "from-play-one" {
			t.Errorf("new play's HostVariables[trail] = %v, want runtime value carried over", status2.HostVariables["a"]["trail"])
		}
	})

	t.Run("fresh runtime", func(t *testing.T) {
		first := newRun(t)
		first.Runtime["a"]["trail"] = "leftover"

		second := newRun(t)

		if len(second.Runtime["a"]) != 0 {
			t.Errorf("fresh RunState.Runtime[a] = %v, want empty", second.Runtime["a"])
		}
	})

	t.Run("concurrent hosts", func(t *testing.T) {
		rs := newRun(t)
		names := []string{"a", "b", "c"}

		var wg sync.WaitGroup
		for _, name := range names {
			wg.Go(func() {
				for iter := 0; iter < 50; iter++ {
					rs.Runtime[name]["nested"] = map[string]any{"owner": name, "iter": iter}
					hosts := map[string]*inventory.Host{name: rs.Inventory.Hosts[name]}
					status := NewRunStatus(hosts, variables.Sources{}, rs.Runtime)
					nested, ok := status.HostVariables[name]["nested"].(map[string]any)
					if !ok || nested["owner"] != name {
						t.Errorf("host %q resolved nested.owner = %v, want %q (no cross-host leakage)", name, nested["owner"], name)
					}
					// Mutating the resolved snapshot must never reach back into
					// another host's runtime store or a later resolution.
					nested["owner"] = "corrupted"
				}
			})
		}
		wg.Wait()

		for _, name := range names {
			hosts := map[string]*inventory.Host{name: rs.Inventory.Hosts[name]}
			status := NewRunStatus(hosts, variables.Sources{}, rs.Runtime)
			nested := status.HostVariables[name]["nested"].(map[string]any)
			if nested["owner"] != name {
				t.Errorf("after all writes, host %q final nested.owner = %v, want %q (prior mutated snapshot must not have aliased the store)", name, nested["owner"], name)
			}
		}
	})
}
