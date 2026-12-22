// errors_test.go exercises D13's three and.errors policies end to end
// through Tasks.Run - saves, events and totals - rather than just the
// decorateModule unit in isolation (decorate_test.go).

package tasks

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/templar"
)

// failsFor templates a shell command that exits nonzero only when this
// host's label matches failHost, and succeeds (exit 0, no stdout noise)
// for every other host.
func failsFor(failHost string) string {
	return `test "{{ .label }}" != "` + failHost + `"`
}

func taskFailedEventsFor(sink *collectSink, host string) []events.TaskFailed {
	var out []events.TaskFailed
	for _, e := range sink.events() {
		if f, ok := e.(events.TaskFailed); ok && f.Host == host {
			out = append(out, f)
		}
	}
	return out
}

func TestAndErrorsDefaultFailDropsOnlyThatHostAndPlayContinues(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "good", "bad")
	rs.Status.HostVariables["good"]["label"] = "good"
	rs.Status.HostVariables["bad"]["label"] = "bad"

	first := &Task{Name: "first", Module: shellModule(t, failsFor("bad")), Save: "result"}
	second := &Task{Name: "second", Module: shellModule(t, "true"), Save: "result2"}

	err := Tasks{first, second}.Run(t.Context(), rs)
	if err != nil {
		t.Fatalf("Tasks.Run: %v, want nil - the surviving host keeps the play going", err)
	}
	rs.Stop()

	if _, ok := rs.Status.FailedHosts["bad"]; !ok {
		t.Fatal("bad should be dropped from the play by the default fail policy")
	}
	if _, ok := rs.Status.FailedHosts["good"]; ok {
		t.Fatal("good should not be dropped")
	}
	if _, ok := rs.Status.HostVariables["good"]["result2"]; !ok {
		t.Fatal("good should have run the second task")
	}
	if _, ok := rs.Status.HostVariables["bad"]["result2"]; ok {
		t.Fatal("bad left the play - it must never see the second task")
	}
	failed := taskFailedEventsFor(sink, "bad")
	if len(failed) != 1 || failed[0].Ignored {
		t.Fatalf("bad's TaskFailed events = %#v, want exactly one, not ignored", failed)
	}
}

func TestAndErrorsIgnoreStaysVisibleButKeepsTheHostInThePlay(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "good", "bad")
	rs.Status.HostVariables["good"]["label"] = "good"
	rs.Status.HostVariables["bad"]["label"] = "bad"

	first := &Task{
		Name:   "first",
		Module: shellModule(t, failsFor("bad")),
		And:    &modules.And{Errors: modules.ErrorsIgnore},
		Save:   "result",
	}
	second := &Task{Name: "second", Module: shellModule(t, "true"), Save: "result2"}

	if err := (Tasks{first, second}).Run(t.Context(), rs); err != nil {
		t.Fatalf("Tasks.Run: %v, want nil", err)
	}
	rs.Stop()

	if _, ok := rs.Status.FailedHosts["bad"]; ok {
		t.Fatal("an ignored failure must not drop its host from the play")
	}
	badResult, ok := rs.Status.HostVariables["bad"]["result"].(map[string]interface{})
	if !ok {
		t.Fatalf("bad's saved result = %#v, want a map", rs.Status.HostVariables["bad"]["result"])
	}
	if badResult["failed"] != true {
		t.Fatalf("bad's saved result[failed] = %v, want true - ignore keeps the failure visible in the save", badResult["failed"])
	}
	if _, ok := rs.Status.HostVariables["bad"]["result2"]; !ok {
		t.Fatal("bad should still have run the second task - ignore continues execution")
	}
	failed := taskFailedEventsFor(sink, "bad")
	if len(failed) != 1 || !failed[0].Ignored {
		t.Fatalf("bad's TaskFailed events = %#v, want exactly one, marked Ignored", failed)
	}
}

func TestAndErrorsAbortCancelsEveryHostAndPreventsTheSecondTask(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "good", "bad")
	rs.Status.HostVariables["good"]["label"] = "good"
	rs.Status.HostVariables["bad"]["label"] = "bad"

	first := &Task{
		Name:   "first",
		Module: shellModule(t, failsFor("bad")),
		And:    &modules.And{Errors: modules.ErrorsAbort},
		Save:   "result",
	}
	second := &Task{Name: "second", Module: shellModule(t, "true"), Save: "result2"}

	err := Tasks{first, second}.Run(t.Context(), rs)
	if _, ok := err.(*NoLiveHostsError); !ok {
		t.Fatalf("Tasks.Run = %T: %v, want *NoLiveHostsError - abort drops every host", err, err)
	}
	rs.Stop()

	if _, ok := rs.Status.FailedHosts["bad"]; !ok {
		t.Fatal("bad should be dropped by its own abort")
	}
	if _, ok := rs.Status.FailedHosts["good"]; !ok {
		t.Fatal("good should be dropped too - abort cancels across every host in the play")
	}
	if _, ok := rs.Status.HostVariables["good"]["result2"]; ok {
		t.Fatal("abort must prevent the second task from ever running, even on a host with no failure of its own")
	}
	if _, ok := rs.Status.HostVariables["bad"]["result2"]; ok {
		t.Fatal("abort must prevent the second task from ever running")
	}
}

// TestAndErrorsIgnoreNeverMasksAConnectionFailure proves D13's "connection
// ... errors cannot be ignored or hidden by reporting": and.errors only
// ever stamps a disposition onto a Failed response the module itself
// returned (internal/engine/runner.go), never a Go error from Prepare's
// dial, so a bad connection drops its host regardless of policy.
func TestAndErrorsIgnoreNeverMasksAConnectionFailure(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "unreachable")
	host := rs.Status.Hosts["unreachable"]
	host.Variables["gear_connection"] = "ssh"
	host.Variables["gear_ssh_private_key"] = filepath.Join(t.TempDir(), "missing")

	task := &Task{Name: "t", Module: matchedModule{}, And: &modules.And{Errors: modules.ErrorsIgnore}}
	err := task.Run(t.Context(), rs)
	var noHosts *NoLiveHostsError
	if !errors.As(err, &noHosts) {
		t.Fatalf("Task.Run = %v, want *NoLiveHostsError - a connection failure must stay fatal under and.errors: ignore", err)
	}
}

// TestReportFailedFalseContrastsWithAndErrorsIgnore proves these two
// keywords solve different problems (D12 vs D13): report.failed: false
// reclassifies the verdict itself, so the result is never a failure at
// all; and.errors: ignore leaves the verdict as a failure but keeps the
// host in the play. Confusing one for the other would silently change
// what a save, event or total reports.
func TestReportFailedFalseContrastsWithAndErrorsIgnore(t *testing.T) {
	alwaysFails := "exit 1"

	t.Run("report.failed: false hides the failure entirely", func(t *testing.T) {
		sink := &collectSink{}
		rs := newTestRunState(t, sink, "solo")
		falseCond, err := templar.ParseCondition("false")
		if err != nil {
			t.Fatalf("ParseCondition: %v", err)
		}
		task := &Task{Name: "t", Module: shellModule(t, alwaysFails), Report: &Report{Failed: falseCond}, Save: "result"}
		if err := task.Run(t.Context(), rs); err != nil {
			t.Fatalf("Task.Run: %v", err)
		}
		rs.Stop()

		if _, ok := rs.Status.FailedHosts["solo"]; ok {
			t.Fatal("report.failed: false must keep the host in the play")
		}
		result := rs.Status.HostVariables["solo"]["result"].(map[string]interface{})
		if result["failed"] != false {
			t.Fatalf("result[failed] = %v, want false", result["failed"])
		}
		if n := len(taskFailedEventsFor(sink, "solo")); n != 0 {
			t.Fatalf("TaskFailed events = %d, want 0 - report.failed: false is not a failure at all", n)
		}
	})

	t.Run("and.errors: ignore keeps the failure visible", func(t *testing.T) {
		sink := &collectSink{}
		rs := newTestRunState(t, sink, "solo")
		task := &Task{Name: "t", Module: shellModule(t, alwaysFails), And: &modules.And{Errors: modules.ErrorsIgnore}, Save: "result"}
		if err := task.Run(t.Context(), rs); err != nil {
			t.Fatalf("Task.Run: %v", err)
		}
		rs.Stop()

		if _, ok := rs.Status.FailedHosts["solo"]; ok {
			t.Fatal("and.errors: ignore must keep the host in the play")
		}
		result := rs.Status.HostVariables["solo"]["result"].(map[string]interface{})
		if result["failed"] != true {
			t.Fatalf("result[failed] = %v, want true - ignore does not hide the failure", result["failed"])
		}
		if n := len(taskFailedEventsFor(sink, "solo")); n != 1 {
			t.Fatalf("TaskFailed events = %d, want 1", n)
		}
	})
}
