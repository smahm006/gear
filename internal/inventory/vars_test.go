package inventory

import (
	"testing"

	"github.com/smahm006/gear/internal/variables"
)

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

	sources := variables.Sources{Files: []variables.File{{Values: vars_files}}, Inline: play_vars, Extra: extra_vars}
	resolved := sources.Resolve(host.VariableInput(), runtime)
	if resolved.Values["x"] != "extra-value" {
		t.Fatalf("resolved x = %v, want %q (extra-vars is strongest)", resolved.Values["x"], "extra-value")
	}

	sources.Extra = nil
	resolved = sources.Resolve(host.VariableInput(), runtime)
	if resolved.Values["x"] != "runtime-value" {
		t.Fatalf("resolved x = %v, want %q (runtime beats play vars)", resolved.Values["x"], "runtime-value")
	}

	resolved = sources.Resolve(host.VariableInput(), nil)
	if resolved.Values["x"] != "play-value" {
		t.Fatalf("resolved x = %v, want %q (play vars beat vars_files)", resolved.Values["x"], "play-value")
	}

	sources.Inline = nil
	resolved = sources.Resolve(host.VariableInput(), nil)
	if resolved.Values["x"] != "vars-files-value" {
		t.Fatalf("resolved x = %v, want %q (vars_files beat host vars)", resolved.Values["x"], "vars-files-value")
	}
}
