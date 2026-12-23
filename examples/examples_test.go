// Package examples_test checks the shipped examples against the real loaders and local runner.
package examples_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/events"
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

type exampleRun struct {
	messages      []string
	notifications []string
	counts        events.HostCounts
	runtime       map[string]any
	err           error
}

func (r *exampleRun) Handle(env events.Envelope) {
	switch e := env.Event.(type) {
	case events.TaskEcho:
		r.messages = append(r.messages, e.Message)
	case events.NotificationPreview:
		r.notifications = append(r.notifications, e.Name)
	}
}

// newExampleRunner isolates HOME and the working directory, stubs the host
// probes and returns a function that runs the shipped playbook.
func newExampleRunner(t *testing.T) func(check bool, extra_vars ...string) exampleRun {
	t.Helper()
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("HOME", dir)

	bin := t.TempDir()
	for name, script := range map[string]string{
		"hostname": "echo demo",
		"df":       "printf 'header\\nfs 40000 20000 20000 50%% /\\n'",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":/usr/bin:/bin")

	return func(check bool, extra_vars ...string) exampleRun {
		t.Helper()
		inv := inventory.NewInventory()
		if err := inv.Load(filepath.Join(root, "inventory/inventory.yml")); err != nil {
			t.Fatal(err)
		}
		flags := &cli.Flags{
			PlaybookPath: filepath.Join(root, "playbook/playbook.yml"),
			Forks:        1,
			CheckMode:    check,
			ExtraVars:    extra_vars,
		}
		cfg := &cli.Config{}
		book := playbook.NewPlaybook()
		if err := book.Load(flags, cfg, inv); err != nil {
			t.Fatal(err)
		}
		var result exampleRun
		tally := events.NewTally()
		rs := state.NewRunState(flags, cfg, inv, tally, &result)
		result.err = book.Run(t.Context(), rs)
		rs.Stop()
		result.counts = tally.Counts()["localhost"]
		result.runtime = rs.Runtime["localhost"]
		return result
	}
}

func TestApplicationServer(t *testing.T) {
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
}

func checkFreeSpace(t *testing.T, name string, runtime map[string]any, preview bool) {
	t.Helper()
	free_space, _ := runtime["free_space"].(map[string]any)
	if preview {
		if free_space["skip_reason"] != "check_mode" || free_space["out"] != nil || free_space["rc"] != nil || free_space["err"] != nil {
			t.Errorf("%s: free_space = %#v, want a skip without command results", name, free_space)
		}
	} else if free_space["out"] != "20000\n" || free_space["rc"] != 0 {
		t.Errorf("%s: free_space = %#v, want 20000 and exit 0", name, free_space)
	}

}

func checkApplicationTree(t *testing.T, name, config string, want_mode os.FileMode) {
	t.Helper()
	if want_mode == 0 {
		assertAbsent(t, "app")
		return
	}
	for _, path := range []string{"app", "app/config", "app/data", "app/logs"} {
		if info, err := os.Stat(path); err != nil || !info.IsDir() {
			t.Errorf("%s: stat %s = %v, want a directory", name, path, err)
		}
	}
	info, err := os.Stat(config)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if got := info.Mode(); got != want_mode {
		t.Errorf("%s: %s mode = %o, want %o", name, config, got, want_mode)
	}
}

func TestApplicationServerFailedPrerequisite(t *testing.T) {
	run := newExampleRunner(t)
	got := run(false, "min_free_kb=20001")
	if got.err == nil || got.counts.Failed != 1 || got.counts.Changed != 0 {
		t.Errorf("run = %v with counts %+v, want one failure and no changes", got.err, got.counts)
	}
	assertAbsent(t, "app")
}

func assertAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("stat %s = %v, want absent", path, err)
	}
}
