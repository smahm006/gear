// Package examples_test checks the shipped examples against the real loaders and local runner.
package examples_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook"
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

func TestApplicationServer(t *testing.T) {
	t.Run("converges, repairs and previews", func(t *testing.T) {
		run := newExampleRunner(t)
		const (
			config   = "app/config/staging.conf"
			ready    = "The staging environment is ready. Configuration "
			preview  = "Preview only, nothing was written. The staging configuration "
			reload   = "Reload the staging configuration on demo"
			would    = "Would reload the staging configuration on demo"
			notified = "configuration changed"
		)

		steps := []struct {
			name              string
			check             bool
			drift             bool
			want_changed      int
			want_skipped      int
			want_potential    int
			want_messages     []string
			want_notification []string
			// want_mode is the configuration's mode afterwards, zero when the
			// application tree must not exist.
			want_mode os.FileMode
		}{
			{
				name: "fresh preview", check: true, want_skipped: 7, want_potential: 1,
				want_messages:     []string{would, preview + "may change"},
				want_notification: []string{notified},
			},
			{
				name: "apply", want_changed: 5, want_mode: 0o600,
				want_messages: []string{reload, ready + "updated"},
			},
			{
				name: "repeat", want_mode: 0o600,
				want_messages: []string{ready + "unchanged"},
			},
			{
				name: "drift preview", check: true, drift: true, want_skipped: 7, want_potential: 1, want_mode: 0o644,
				want_messages:     []string{would, preview + "may change"},
				want_notification: []string{notified},
			},
			{
				name: "repair", want_changed: 1, want_mode: 0o600,
				want_messages: []string{reload, ready + "updated"},
			},
		}

		// The steps share one working directory and must run in order.
		for _, step := range steps {
			if step.drift {
				if err := os.Chmod(config, 0o644); err != nil {
					t.Fatal(err)
				}
			}

			got := run(step.check)

			if got.err != nil {
				t.Fatalf("%s: %v", step.name, got.err)
			}
			if got.counts.Changed != step.want_changed || got.counts.Skipped != step.want_skipped || got.counts.Potential != step.want_potential || got.counts.Failed != 0 {
				t.Errorf("%s: counts = %+v, want %d changed, %d skipped, %d potential, 0 failed", step.name, got.counts, step.want_changed, step.want_skipped, step.want_potential)
			}
			if !slices.Equal(got.messages, step.want_messages) {
				t.Errorf("%s: messages = %q, want %q", step.name, got.messages, step.want_messages)
			}
			if !slices.Equal(got.notifications, step.want_notification) {
				t.Errorf("%s: preview notifications = %q, want %q", step.name, got.notifications, step.want_notification)
			}

			checkFreeSpace(t, step.name, got.runtime, step.check)
			checkApplicationTree(t, step.name, config, step.want_mode)
		}
	})

	t.Run("failed prerequisite", func(t *testing.T) {
		run := newExampleRunner(t)

		got := run(false, "min_free_kb=20001")

		if got.err == nil || got.counts.Failed != 1 || got.counts.Changed != 0 {
			t.Errorf("run = %v with counts %+v, want one failure and no changes", got.err, got.counts)
		}
		assertAbsent(t, "app")
	})
}
