package playbook

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook/state"
	"github.com/smahm006/gear/internal/secrets"
	"github.com/smahm006/gear/internal/tasks"
)

func TestPlaybookRoles(t *testing.T) {
	t.Run("variable ladder", func(t *testing.T) {
		rs := buildRunState(t, "testdata/run/test_playbook_roles/variable_ladder/site.yml")
		var p Playbook

		if err := p.Load(rs.ParsedFlags, &cli.Config{}, rs.Inventory); err != nil {
			t.Fatalf("Playbook.Load: %v", err)
		}
		if err := p.Run(t.Context(), rs); err != nil {
			t.Fatalf("Playbook.Run: %v", err)
		}

		result, _ := rs.Status.HostVariables["local"]["result"].(map[string]any)
		if got, want := result["out"], "entry/vars/defaults/play"; got != want {
			t.Errorf("rendered ladder = %q, want %q", got, want)
		}
	})

	t.Run("tag union", func(t *testing.T) {
		base := t.TempDir()
		writeRoleFile(t, base, "r", "name: r\ntasks: [main.yml]\ntags: [fromyml]\n")
		path := writePlaybookFile(t, base, "site.yml", "- groups: [web]\n  roles:\n    - {role: r, tags: [fromspec]}\n")
		inv := inventory.NewInventory()
		inv.Groups["web"] = inventory.NewGroup("web")
		flags := &cli.Flags{PlaybookPath: path, Tags: "fromspec AND fromyml"}
		var p Playbook

		err := p.Load(flags, &cli.Config{}, inv)

		if err != nil {
			t.Fatalf("Playbook.Load: %v", err)
		}
		if len(p[0].sequence) != 1 {
			t.Errorf("--tags %s selected %d tasks, want 1", flags.Tags, len(p[0].sequence))
		}
	})
}

func TestPlaybookFailures(t *testing.T) {
	t.Run("abort stops later plays", func(t *testing.T) {
		marker := filepath.Join(t.TempDir(), "marker")
		rs := buildRunState(t, "testdata/run/test_playbook_failures/abort/site.yml")
		rs.ParsedFlags.ExtraVars = []string{"marker=" + marker}
		var p Playbook
		if err := p.Load(rs.ParsedFlags, &cli.Config{}, rs.Inventory); err != nil {
			t.Fatalf("Playbook.Load: %v", err)
		}

		err := p.Run(t.Context(), rs)

		if err == nil {
			t.Fatal("expected Playbook.Run to propagate the abort as an error")
		}
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Fatalf("second play ran (marker exists, stat error = %v) - abort must prevent later plays", err)
		}
	})

	t.Run("withdrawn host skips later plays", func(t *testing.T) {
		dir := t.TempDir()
		marker := filepath.Join(dir, "marker")
		inventory_path := writePlaybookFile(t, dir, "inventory.yml", "web:\n  hosts:\n"+
			"    healthy:\n      vars: {gear_connection: local, label: healthy}\n"+
			"    broken:\n      vars: {gear_ssh_private_key: "+filepath.Join(dir, "missing")+"}\n")
		inv := inventory.NewInventory()
		if err := inv.Load(inventory_path); err != nil {
			t.Fatalf("Inventory.Load: %v", err)
		}
		path := writePlaybookFile(t, dir, "site.yml", "- groups: [web]\n  pre:\n    - !shell {cmd: 'true'}\n"+
			"- groups: [web]\n  pre:\n    - !shell {cmd: 'echo {{ .label }} >> "+marker+"'}\n")
		flags := &cli.Flags{PlaybookPath: path, Forks: 2}
		var p Playbook
		if err := p.Load(flags, &cli.Config{}, inv); err != nil {
			t.Fatalf("Playbook.Load: %v", err)
		}
		rs := state.NewRunState(flags, &cli.Config{}, inv, secrets.NewRegistry())
		t.Cleanup(rs.Stop)

		err := p.Run(t.Context(), rs)

		var failed *FailedHostsError
		if !errors.As(err, &failed) || !slices.Equal(failed.Hosts, []string{"broken"}) {
			t.Fatalf("Playbook.Run = %v, want broken failed", err)
		}
		if data, err := os.ReadFile(marker); err != nil || string(data) != "healthy\n" {
			t.Errorf("second play ran on %q, %v, want healthy only", data, err)
		}
		if _, ok := rs.Status.FailedHosts["broken"]; ok {
			t.Error("second play counted the withdrawn host again")
		}

		// With every host withdrawn the later play has nothing to run on.
		rs.ParsedFlags.Limit = "broken"
		var only_broken Playbook
		if err := only_broken.Load(rs.ParsedFlags, &cli.Config{}, inv); err != nil {
			t.Fatalf("Playbook.Load: %v", err)
		}
		later_play := only_broken[1:]
		err = later_play.Run(t.Context(), rs)
		var no_hosts *tasks.NoLiveHostsError
		if !errors.As(err, &no_hosts) {
			t.Errorf("Playbook.Run = %v, want *NoLiveHostsError", err)
		}
	})

	for _, tc := range []struct {
		name, first, second, policy string
		want                        []string
	}{
		{name: "different hosts", first: `test "{{.tag}}" != gamma`, second: `test "{{.tag}}" != alpha`, want: []string{"a", "c"}},
		{name: "same host", first: `test "{{.tag}}" != beta`, second: `test "{{.tag}}" != beta`, want: []string{"b"}},
		{name: "ignored", first: `test "{{.tag}}" != gamma`, second: `test "{{.tag}}" != alpha`, policy: ", and: {errors: ignore}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var doc string
			for _, command := range []string{tc.first, tc.second} {
				doc += "- groups: [ga, gb, gc]\n  pre:\n    - !shell {cmd: '" + command + "'" + tc.policy + "}\n"
			}
			path := writePlaybookFile(t, t.TempDir(), "site.yml", doc)
			rs := buildThreeHostRunState(t, path, nil)
			var p Playbook
			if err := p.Load(rs.ParsedFlags, &cli.Config{}, rs.Inventory); err != nil {
				t.Fatalf("Playbook.Load: %v", err)
			}

			err := p.Run(t.Context(), rs)

			if len(tc.want) == 0 {
				if err != nil {
					t.Fatalf("Playbook.Run = %v, want nil", err)
				}
				return
			}
			var failed *FailedHostsError
			if !errors.As(err, &failed) {
				t.Fatalf("Playbook.Run = %v, want *FailedHostsError", err)
			}
			if !slices.Equal(failed.Hosts, tc.want) {
				t.Errorf("failed hosts = %v, want %v", failed.Hosts, tc.want)
			}
		})
	}
}
