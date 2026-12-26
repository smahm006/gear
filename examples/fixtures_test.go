package examples_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook"
	"github.com/smahm006/gear/internal/playbook/state"
	"github.com/smahm006/gear/internal/secrets"
)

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
		rs := state.NewRunState(flags, cfg, inv, secrets.NewRegistry(), tally, &result)
		result.err = book.Run(t.Context(), rs)
		rs.Stop()
		result.counts = tally.Counts()["localhost"]
		result.runtime = rs.Runtime["localhost"]
		return result
	}
}
