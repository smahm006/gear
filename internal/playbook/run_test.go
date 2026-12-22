package playbook

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook/state"
)

// buildRunState wires a single local host under group "web", so a play can
// run a role end to end without touching the real network.
func buildRunState(t *testing.T, playbookPath string) *state.RunState {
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
	rs := state.NewRunState(flags, &cli.Config{}, inv)
	t.Cleanup(rs.Stop)
	return rs
}

// writeRoleFile drops a role.yml at <base>/roles/<name>/role.yml plus a
// single shell task rendering {{.who}} and saving it under "result".
func writeRoleFile(t *testing.T, base, name, roleYAML string) {
	t.Helper()
	dir := filepath.Join(base, "roles", name)
	if err := os.MkdirAll(filepath.Join(dir, "tasks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "role.yml"), []byte(roleYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	task := "- !shell {name: render, cmd: \"printf %s {{.who}}\", save: result}\n"
	if err := os.WriteFile(filepath.Join(dir, "tasks", "main.yml"), []byte(task), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFourTierRoleVariableLadder(t *testing.T) {
	tests := []struct {
		name, role, entry, want string
	}{
		{name: "play defaults alone", want: "play"},
		{name: "role defaults alone", role: "defaults: {who: defaults}", want: "defaults"},
		{name: "role vars alone", role: "vars: {who: vars}", want: "vars"},
		{name: "role vars override defaults", role: "defaults: {who: defaults}\nvars: {who: vars}", want: "vars"},
		{name: "entry overrides role vars", role: "defaults: {who: defaults}\nvars: {who: vars}", entry: ", vars: {who: entry}", want: "entry"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			writeRoleFile(t, base, "r", "name: r\ntasks: [main.yml]\n"+tc.role+"\n")
			path := filepath.Join(base, "site.yml")
			play := "- groups: [web]\n  defaults: {who: play}\n  roles: [{role: r" + tc.entry + "}]\n"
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
			result, _ := rs.Status.HostVariables["local"]["result"].(map[string]any)
			if got := result["out"]; got != tc.want {
				t.Errorf("rendered who = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRoleTagsSelectAcrossRoleFileAndPlayEntry(t *testing.T) {
	base := t.TempDir()
	writeRoleFile(t, base, "r", "name: r\ntasks: [main.yml]\ntags: [fromyml]\n")
	playbookYAML := "- groups: [web]\n" +
		"  roles:\n" +
		"    - {role: r, tags: [fromspec]}\n"
	path := filepath.Join(base, "site.yml")
	if err := os.WriteFile(path, []byte(playbookYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tag := range []string{"fromspec", "fromyml"} {
		flags := &cli.Flags{PlaybookPath: path, Tags: tag}
		inv := inventory.NewInventory()
		inv.Groups["web"] = inventory.NewGroup("web")
		var p Playbook
		if err := p.Load(flags, &cli.Config{}, inv); err != nil {
			t.Fatalf("Playbook.Load with --tags %s: %v", tag, err)
		}
		if len(p[0].sequence) != 1 {
			t.Errorf("--tags %s selected %d tasks, want 1", tag, len(p[0].sequence))
		}
	}
}

// TestAndErrorsAbortPreventsLaterPlays proves D13's "prevent later plays":
// an and.errors: abort failure in the first play's only task must stop the
// playbook before the second play ever starts, rather than merely dropping
// the failing host from the first play.
func TestAndErrorsAbortPreventsLaterPlays(t *testing.T) {
	base := t.TempDir()
	marker := filepath.Join(base, "marker")
	playbookYAML := "" +
		"- groups: [web]\n" +
		"  pre:\n" +
		"    - !shell {name: boom, cmd: \"exit 1\", and: {errors: abort}}\n" +
		"- groups: [web]\n" +
		"  pre:\n" +
		"    - !shell {name: touch, cmd: \"touch " + marker + "\"}\n"
	path := filepath.Join(base, "site.yml")
	if err := os.WriteFile(path, []byte(playbookYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	rs := buildRunState(t, path)
	var p Playbook
	if err := p.Load(rs.ParsedFlags, &cli.Config{}, rs.Inventory); err != nil {
		t.Fatalf("Playbook.Load: %v", err)
	}
	if err := p.Run(t.Context(), rs); err == nil {
		t.Fatal("expected Playbook.Run to propagate the abort as an error")
	}

	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("second play ran (marker exists, stat error = %v) - abort must prevent later plays", err)
	}
}
