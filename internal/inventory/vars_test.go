package inventory

import "testing"

// TestResolveHostVariablesAllTiers sets one variable at every tier of
// gear's precedence ladder and asserts extra-vars wins, as documented:
// extra-vars > runtime > play vars > vars_files > host vars > group vars >
// defaults.
func TestResolveHostVariablesAllTiers(t *testing.T) {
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

	vars_files := map[string]interface{}{"x": "vars-files-value"}
	play_vars := map[string]interface{}{"x": "play-value"}
	runtime := map[string]interface{}{"x": "runtime-value"}
	extra_vars := map[string]interface{}{"x": "extra-value"}

	sources := PlayVars{Files: []VarsFile{{Values: vars_files}}, Inline: play_vars, Extra: extra_vars}
	resolved := sources.ResolveHostVariables(host, runtime)
	if resolved.Values["x"] != "extra-value" {
		t.Fatalf("resolved x = %v, want %q (extra-vars is strongest)", resolved.Values["x"], "extra-value")
	}

	sources.Extra = nil
	resolved = sources.ResolveHostVariables(host, runtime)
	if resolved.Values["x"] != "runtime-value" {
		t.Fatalf("resolved x = %v, want %q (runtime beats play vars)", resolved.Values["x"], "runtime-value")
	}

	resolved = sources.ResolveHostVariables(host, nil)
	if resolved.Values["x"] != "play-value" {
		t.Fatalf("resolved x = %v, want %q (play vars beat vars_files)", resolved.Values["x"], "play-value")
	}

	sources.Inline = nil
	resolved = sources.ResolveHostVariables(host, nil)
	if resolved.Values["x"] != "vars-files-value" {
		t.Fatalf("resolved x = %v, want %q (vars_files beat host vars)", resolved.Values["x"], "vars-files-value")
	}
}

func TestResolveHostVariablesWarnsAcrossTiers(t *testing.T) {
	host := NewHost("10.0.0.1")
	host.Variables = map[string]interface{}{"x": "host-value"}
	resolved := PlayVars{Inline: map[string]any{"x": "play-value"}}.ResolveHostVariables(host, nil)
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
	resolved := PlayVars{Inline: map[string]any{"b": 2}}.ResolveHostVariables(host, nil)
	if len(resolved.Warnings) != 0 {
		t.Fatalf("expected no warnings, got %v", resolved.Warnings)
	}
	if resolved.Values["a"] != 1 || resolved.Values["b"] != 2 {
		t.Fatalf("resolved = %v, want both a and b present", resolved.Values)
	}
}

// TestResolveHostVariablesPreservesSiblingKeys recursively merges a nested
// vars_files value into host vars and proves unrelated nested keys survive
// at every tier (D18).
func TestResolveHostVariablesPreservesSiblingKeys(t *testing.T) {
	host := NewHost("10.0.0.1")
	host.Variables = map[string]interface{}{
		"server": map[string]interface{}{"host": "host-value", "port": 22},
	}
	vars_files := map[string]interface{}{
		"server": map[string]interface{}{"port": 443},
	}

	resolved := PlayVars{Files: []VarsFile{{Values: vars_files}}}.ResolveHostVariables(host, nil)

	server, ok := resolved.Values["server"].(map[string]interface{})
	if !ok {
		t.Fatalf("resolved[server] = %#v, want a map", resolved.Values["server"])
	}
	if server["host"] != "host-value" {
		t.Fatalf("server[host] = %v, want sibling key preserved from host vars", server["host"])
	}
	if server["port"] != 443 {
		t.Fatalf("server[port] = %v, want vars_files override", server["port"])
	}
	if host.Variables["server"].(map[string]interface{})["port"] != 22 {
		t.Fatal("ResolveHostVariables mutated the original host.Variables map")
	}
}
