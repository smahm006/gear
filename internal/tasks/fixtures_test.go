package tasks

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook/state"
	"github.com/smahm006/gear/internal/secrets"
	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/variables"
)

// newTestRunState builds a run-scoped state with the given hosts, all
// local - IsLocal() is forced via gear_connection, not the name, so a test
// can use more than one "localhost".
func newTestRunState(t *testing.T, sink events.Sink, hostNames ...string) *state.RunState {
	t.Helper()
	inv := inventory.NewInventory()
	hosts := make(map[string]*inventory.Host, len(hostNames))
	for _, name := range hostNames {
		h := inventory.NewHost(name)
		h.Variables["gear_connection"] = "local"
		hosts[name] = h
		inv.Hosts[name] = h
	}
	// Delegates may be outside the current play.
	rs := state.NewRunState(&cli.Flags{Forks: 10}, &cli.Config{}, inv, secrets.NewRegistry(), sink)
	t.Cleanup(rs.Stop)

	for _, name := range hostNames {
		rs.Runtime[name] = make(variables.Runtime)
	}
	rs.Status = state.NewRunStatus(hosts, variables.Sources{}, rs.Runtime)
	return rs
}

// addDelegateHost declares an inventory target outside the play.
func addDelegateHost(rs *state.RunState, name string) {
	h := inventory.NewHost(name)
	h.Variables["gear_connection"] = "local"
	rs.Inventory.Hosts[name] = h
}

// unreachableRunState holds one SSH host with a missing key, so any dial fails.
func unreachableRunState(t *testing.T, sink events.Sink) *state.RunState {
	t.Helper()
	rs := newTestRunState(t, sink, "unreachable")
	host := rs.Status.Hosts["unreachable"]
	host.Variables["gear_connection"] = "ssh"
	host.Variables["gear_ssh_private_key"] = filepath.Join(t.TempDir(), "missing")
	return rs
}

// echoTask builds a handler that shows its own runs.
func echoTask(name, subscribe string) *Task {
	return &Task{Name: name, Module: &modules.Echo{Msg: name + " ran"}, With: &modules.With{Subscribe: subscribe}}
}

// shellReportTask builds a saved shell task with report controls.
func shellReportTask(t *testing.T, cmd string, report *Report) *Task {
	t.Helper()
	return &Task{Name: "t", Module: shellModule(t, cmd), Report: report, Save: "result"}
}

// stubDiscovery keeps L1 independent of the controller's hostname and kernel.
func stubDiscovery(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for name, output := range map[string]string{"hostname": "web01", "uname": "Linux 6.1 x86_64"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\necho '"+output+"'\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
}

func hostWithGearSudo(name string, value any) *inventory.Host {
	h := inventory.NewHost(name)
	if value != nil {
		h.Variables["gear_sudo"] = value
	}
	return h
}

func taskWithTags(name string, tags ...string) *Task {
	return &Task{
		Name: name,
		With: &modules.With{Tags: tags},
	}
}

func buildTasks() []*Task {
	return []*Task{
		taskWithTags("install", "deploy", "web"),
		taskWithTags("restart", "deploy"),
		taskWithTags("backup", "db"),
		{Name: "untagged", With: &modules.With{}},
	}
}
