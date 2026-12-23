// Package examples_test checks the shipped examples against the real loaders and local runner.
package examples_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook"
	"github.com/smahm006/gear/internal/playbook/state"
	"github.com/smahm006/gear/internal/roles"
	"github.com/smahm006/gear/internal/tasks"
	"github.com/smahm006/gear/internal/yamlx"
)

func TestEveryExampleFileParses(t *testing.T) {
	err := filepath.WalkDir(".", func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || (!strings.HasSuffix(path, ".yml") && !strings.HasSuffix(path, ".yaml")) {
			return nil
		}
		if filepath.Dir(path) == "inventory" {
			return inventory.NewInventory().Load(path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		var target any
		switch strings.TrimSuffix(d.Name(), filepath.Ext(path)) {
		case "playbook":
			target = &playbook.Playbook{}
		case "role":
			target = &roles.Definition{}
		default:
			target = &tasks.Tasks{}
		}
		if err := yamlx.Unmarshal(path, data, target); err != nil {
			t.Errorf("%s did not parse under strict mode: %v", path, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking examples/: %v", err)
	}
}

func TestExamplePlaybookRunsToCompletion(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	retry_marker := filepath.Join(dir, "retry marker")

	// Exercise and.errors: ignore without invoking the machine's sudo.
	if err := os.WriteFile(filepath.Join(dir, "sudo"), []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")

	inv := inventory.NewInventory()
	if err := inv.Load("inventory/inventory.yml"); err != nil {
		t.Fatalf("Inventory.Load: %v", err)
	}

	flags := &cli.Flags{
		PlaybookPath: "playbook/playbook.yml",
		Forks:        1,
		ExtraVars:    []string{"workfile=" + marker, "retry_marker=" + retry_marker},
	}
	cfg := &cli.Config{}
	rs := state.NewRunState(flags, cfg, inv)
	t.Cleanup(rs.Stop)

	var p playbook.Playbook
	if err := p.Load(flags, cfg, inv); err != nil {
		t.Fatalf("Playbook.Load: %v", err)
	}
	if err := p.Run(t.Context(), rs); err != nil {
		t.Fatalf("Playbook.Run: %v", err)
	}

	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Errorf("post task should have removed %s, stat error = %v", marker, err)
	}
	if _, err := os.Stat(retry_marker); err != nil {
		t.Errorf("retry task should have left %s behind, stat error = %v", retry_marker, err)
	}

	ladder, _ := rs.Status.HostVariables["localhost"]["ladder_output"].(map[string]any)
	ladder_out, _ := ladder["out"].(string)
	want := "role_default_var=set from role.yml's defaults role_level_var=set from role.yml's vars role_assignment_var=set from the play's roles entry play_note=set from the play's vars"
	if !strings.Contains(ladder_out, want) {
		t.Errorf("ladder_output.out = %q, want it to contain %q", ladder_out, want)
	}

	// greeting_output is a loop's saved aggregate (D15): with.items named
	// a variable and no key was selected, so results is an ordered list,
	// one entry per greeting, each carrying its own item's shell output.
	greeting, _ := rs.Status.HostVariables["localhost"]["greeting_output"].(map[string]any)
	results, _ := greeting["results"].([]interface{})
	if len(results) != 2 {
		t.Fatalf("greeting_output.results = %#v, want 2 entries", results)
	}
	for i, want := range []string{"good morning, hello from localhost - local tier", "good evening, hello from localhost - local tier"} {
		entry, _ := results[i].(map[string]interface{})
		out, _ := entry["out"].(string)
		if !strings.Contains(out, want) {
			t.Errorf("greeting_output.results[%d].out = %q, want it to contain %q", i, out, want)
		}
	}
}
