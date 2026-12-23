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

type echoSink []string

func (s *echoSink) Handle(env events.Envelope) {
	if e, ok := env.Event.(events.TaskEcho); ok {
		*s = append(*s, e.Message)
	}
}

func TestPrivateLogs(t *testing.T) {
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Chdir(dir)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "hostname"), []byte("#!/bin/sh\necho demo\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	t.Setenv("HOME", dir)

	const announcement = "Log changes on demo"
	const report = "2 logs ready for staging"
	run := func(check bool, changes int, modes []os.FileMode, want_messages ...string) {
		t.Helper()
		inv := inventory.NewInventory()
		if err := inv.Load(filepath.Join(root, "inventory/inventory.yml")); err != nil {
			t.Fatal(err)
		}
		flags := &cli.Flags{PlaybookPath: filepath.Join(root, "playbook/playbook.yml"), Forks: 1, CheckMode: check}
		cfg := &cli.Config{}
		book := playbook.NewPlaybook()
		if err := book.Load(flags, cfg, inv); err != nil {
			t.Fatal(err)
		}
		var messages echoSink
		tally := events.NewTally()
		rs := state.NewRunState(flags, cfg, inv, tally, &messages)
		err := book.Run(t.Context(), rs)
		rs.Stop()
		if err != nil {
			t.Fatal(err)
		}
		if got := tally.Counts()["localhost"]; got.Changed != changes || got.Failed != 0 {
			t.Errorf("counts = %+v, want %d changes and no failures", got, changes)
		}
		if !slices.Equal(messages, want_messages) {
			t.Errorf("messages = %q, want %q", messages, want_messages)
		}
		shell, _ := rs.Runtime["localhost"]["environment"].(map[string]any)
		if check {
			if shell["skip_reason"] != "check_mode" || shell["out"] != nil || shell["rc"] != nil || shell["err"] != nil {
				t.Errorf("shell preview = %#v, want skip without command results", shell)
			}
		} else if shell["out"] != "staging" || shell["rc"] != 0 {
			t.Errorf("shell result = %#v, want staging and exit 0", shell)
		}
		for i, path := range []string{"deploy.log", "audit.log"} {
			info, err := os.Stat(path)
			if modes == nil {
				if !os.IsNotExist(err) {
					t.Errorf("stat %s = %v, want absent", path, err)
				}
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := info.Mode(); got != modes[i] {
				t.Errorf("%s mode = %o, want %o", path, got, modes[i])
			}
		}
	}

	private := []os.FileMode{0o600, 0o600}
	run(true, 0, nil, announcement)
	run(false, 2, private, announcement, report)
	run(false, 0, private, report)
	if err := os.Chmod("deploy.log", 0o644); err != nil {
		t.Fatal(err)
	}
	run(true, 0, []os.FileMode{0o644, 0o600}, announcement)
	run(false, 1, private, announcement, report)
}
