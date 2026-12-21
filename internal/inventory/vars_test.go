package inventory

import "testing"

// TestResolveHostVariablesAllFiveTiers sets one variable at all five tiers
// of gear's precedence ladder and asserts extra-vars wins, as documented:
// extra-vars > play vars > host vars > group vars > defaults.
func TestResolveHostVariablesAllFiveTiers(t *testing.T) {
	yaml := `
servers:
  vars:
    x: group-value
  hosts:
    10.0.0.1:
      vars:
        x: host-value
`
	inv := NewInventory()
	if err := inv.Load(writeInventory(t, yaml)); err != nil {
		t.Fatalf("Inventory.Load: %v", err)
	}
	host, ok := inv.LookupHost("10.0.0.1")
	if !ok {
		t.Fatal("expected host 10.0.0.1")
	}
	if host.Variables["x"] != "host-value" {
		t.Fatalf("host.Variables[x] = %v, want %q (host should already beat group)", host.Variables["x"], "host-value")
	}

	defaults := map[string]interface{}{"x": "defaults-value"}
	playVars := map[string]interface{}{"x": "play-value"}
	extraVars := map[string]interface{}{"x": "extra-value"}

	resolved := inv.ResolveHostVariables(host, playVars, extraVars, defaults)
	if resolved.Values["x"] != "extra-value" {
		t.Fatalf("resolved x = %v, want %q (extra-vars is strongest)", resolved.Values["x"], "extra-value")
	}
}

func TestResolveHostVariablesWarnsAcrossTiers(t *testing.T) {
	host := NewHost("10.0.0.1")
	host.Variables = map[string]interface{}{"x": "host-value"}
	inv := NewInventory()

	resolved := inv.ResolveHostVariables(host, map[string]interface{}{"x": "play-value"}, nil, nil)
	if len(resolved.Warnings) == 0 {
		t.Fatal("expected a duplicate-tier warning for \"x\"")
	}
	w := resolved.Warnings[0]
	if w.Key != "x" || w.Losing == "" || w.Winning == "" {
		t.Fatalf("warning = %+v, want both locations named", w)
	}
}

func TestResolveHostVariablesWithoutOverlapHasNoWarning(t *testing.T) {
	host := NewHost("10.0.0.1")
	host.Variables = map[string]interface{}{"a": 1}
	inv := NewInventory()

	resolved := inv.ResolveHostVariables(host, map[string]interface{}{"b": 2}, nil, nil)
	if len(resolved.Warnings) != 0 {
		t.Fatalf("expected no warnings, got %v", resolved.Warnings)
	}
	if resolved.Values["a"] != 1 || resolved.Values["b"] != 2 {
		t.Fatalf("resolved = %v, want both a and b present", resolved.Values)
	}
}
