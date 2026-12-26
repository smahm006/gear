package tasks

import (
	"errors"
	"testing"
	"testing/synctest"

	"github.com/smahm006/gear/internal/tasks/modules"
)

func TestDelegation(t *testing.T) {
	t.Run("scoped to one task", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "origin")
		addDelegateHost(rs, "worker")
		rs.Inventory.Hosts["worker"].Variables["gear_sudo"] = "deployer"
		module := &recordingModuleSpy{}
		ts := Tasks{{Module: module, With: &modules.With{DelegateTo: "worker"}}, {Module: module}}

		if err := ts.Run(t.Context(), rs); err != nil {
			t.Fatalf("Run: %v", err)
		}

		if len(module.queried) != 2 {
			t.Fatalf("queries = %d, want 2", len(module.queried))
		}
		if got := module.queried[0]["gear_delegate_host"]; got != "worker" {
			t.Errorf("first task's delegate = %v, want worker", got)
		}
		if got := module.queried[0]["gear_sudo"]; got != "deployer" {
			t.Errorf("first task's sudo = %v, want the delegate's", got)
		}
		if got, ok := module.queried[1]["gear_delegate_host"]; ok {
			t.Errorf("second task's delegate = %v, want none", got)
		}
	})

	t.Run("unknown target fails one host", func(t *testing.T) {
		sink := &eventSinkSpy{}
		rs := newTestRunState(t, sink, "origin", "plain")
		rs.Status.HostVariables["origin"]["target_name"] = "ghost"
		rs.Status.HostVariables["plain"]["target_name"] = "plain"
		task := &Task{Name: "deploy", Module: matchedModuleStub{}, With: &modules.With{DelegateTo: "{{ .target_name }}"}}

		err := task.Run(t.Context(), rs)
		rs.Stop()

		if err != nil {
			t.Errorf("Run = %v, want plain to survive", err)
		}
		if _, ok := rs.Status.FailedHosts["origin"]; !ok {
			t.Error("origin survived an unknown delegate")
		}
		if _, ok := rs.Status.FailedHosts["plain"]; ok {
			t.Error("plain failed while delegating to itself")
		}
		want := `delegate_to: unknown host "ghost"`
		if failed := taskFailedEventsFor(sink, "origin"); len(failed) != 1 || failed[0].Message != want {
			t.Errorf("origin failures = %+v, want one with message %q", failed, want)
		}
	})

	t.Run("origin owns the failure", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "origin")
		addDelegateHost(rs, "worker")
		with := &modules.With{DelegateTo: "worker"}
		// A Go error carries no result, so an earlier task supplies the save.
		ts := Tasks{
			{Name: "save", Module: shellModule(t, "echo saved"), With: with, Save: "result"},
			{Name: "deploy", Module: &failingModuleStub{failErr: errors.New("boom")}, With: with},
		}

		err := ts.Run(t.Context(), rs)

		var no_hosts *NoLiveHostsError
		if !errors.As(err, &no_hosts) {
			t.Errorf("Run = %v, want *NoLiveHostsError", err)
		}
		if _, ok := rs.Status.FailedHosts["origin"]; !ok {
			t.Error("origin does not own the failure")
		}
		if _, ok := rs.Status.FailedHosts["worker"]; ok {
			t.Error("worker was recorded failed, but it is only a delegate")
		}
		result, _ := rs.Status.HostVariables["origin"]["result"].(map[string]any)
		if result["out"] != "saved\n" {
			t.Errorf("origin's result = %v, want the delegated output", result)
		}
		if vars, ok := rs.Runtime["worker"]; ok {
			t.Errorf("worker's saved variables = %v, want none", vars)
		}
	})

	t.Run("shared target is serialised", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			rs := newTestRunState(t, &eventSinkSpy{}, "origin-a", "origin-b")
			addDelegateHost(rs, "worker")
			// Leave enough forks that only the shared target can serialise the hosts.
			rs.ParsedFlags.Forks = 4
			module := &concurrencyModuleSpy{}
			task := &Task{Name: "deploy", Module: module, With: &modules.With{DelegateTo: "worker"}}

			err := task.Run(t.Context(), rs)

			if err != nil || len(rs.Status.FailedHosts) != 0 {
				t.Errorf("Run = %v with failed hosts %v, want both to succeed", err, rs.Status.FailedHosts)
			}
			if module.maxInside != 1 {
				t.Errorf("peak executions on the shared target = %d, want 1", module.maxInside)
			}
		})
	})

	t.Run("implicit localhost", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "origin")
		task := &Task{
			Module: shellModule(t, "echo {{ .gear_delegate_host }}"),
			With:   &modules.With{DelegateTo: "localhost"},
			Save:   "result",
		}

		if err := task.Run(t.Context(), rs); err != nil {
			t.Fatalf("Run: %v", err)
		}

		result, _ := rs.Status.HostVariables["origin"]["result"].(map[string]any)
		if result["out"] != "localhost\n" {
			t.Errorf("result = %v, want localhost as output", result)
		}
	})

	t.Run("passive task with an unknown target", func(t *testing.T) {
		sink := &eventSinkSpy{}
		rs := newTestRunState(t, sink, "origin")
		ts := mustDecodeTasks(t, "- !echo {msg: hello, with: {delegate_to: missing}}\n")

		err := ts.Run(t.Context(), rs)
		rs.Stop()

		var no_hosts *NoLiveHostsError
		if !errors.As(err, &no_hosts) {
			t.Errorf("Run = %v, want *NoLiveHostsError", err)
		}
		want := `delegate_to: unknown host "missing"`
		if failed := taskFailedEventsFor(sink, "origin"); len(failed) != 1 || failed[0].Message != want {
			t.Errorf("failures = %+v, want one with message %q", failed, want)
		}
	})
}
