// Exercise failure policies through saves, events and totals.

package tasks

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/templar"
)

func taskFailedEventsFor(sink *collectSink, host string) []events.TaskFailed {
	var out []events.TaskFailed
	for _, e := range sink.events() {
		if f, ok := e.(events.TaskFailed); ok && f.Host == host {
			out = append(out, f)
		}
	}
	return out
}

func TestFailurePolicy(t *testing.T) {
	for _, tc := range []struct{ name, task, message string }{
		{name: "shell", task: `- !shell
  cmd: 'test "{{ .label }}" != "bad"'`},
		{name: "fail", message: "deployment disabled", task: `- !fail
  msg: deployment disabled
  with: {condition: 'eq .label "bad"'}`},
		{name: "assert", task: `- !assert
  that: 'eq .label "good"'`},
	} {
		for _, policy := range []string{"default", "ignore", "abort"} {
			t.Run(tc.name+"/"+policy, func(t *testing.T) {
				sink := &collectSink{}
				rs := newTestRunState(t, sink, "good", "bad")
				for host, vars := range rs.Status.HostVariables {
					vars["label"] = host
				}
				doc := tc.task + "\n  save: result\n"
				if policy != "default" {
					doc += "  and: {errors: " + policy + "}\n"
				}
				ts := mustDecodeTasks(t, doc+`- !shell {cmd: "true", save: later}`)
				err := ts.Run(t.Context(), rs)
				rs.Stop()
				abort, ignore := policy == "abort", policy == "ignore"
				var no_hosts *NoLiveHostsError
				if (abort && !errors.As(err, &no_hosts)) || (!abort && err != nil) {
					t.Fatalf("Run = %v, want abort = %t", err, abort)
				}
				for host, vars := range rs.Status.HostVariables {
					want_drop := abort || (host == "bad" && !ignore)
					_, dropped := rs.Status.FailedHosts[host]
					_, continued := vars["later"]
					if dropped != want_drop || continued == want_drop {
						t.Errorf("%s: dropped=%t continued=%t, want dropped=%t continued=%t", host, dropped, continued, want_drop, !want_drop)
					}
				}
				result, _ := rs.Status.HostVariables["bad"]["result"].(map[string]any)
				if result["failed"] != true {
					t.Errorf("bad result = %v, want saved failure", result)
				}
				failed := taskFailedEventsFor(sink, "bad")
				if len(failed) != 1 || failed[0].Ignored != ignore {
					t.Fatalf("failures = %+v, want one with ignored=%t", failed, ignore)
				}
				if tc.message != "" && failed[0].Message != tc.message {
					t.Errorf("message = %q, want %q", failed[0].Message, tc.message)
				}
			})
		}
	}
}

func TestAssertAbortInCheckMode(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "one", "two")
	rs.ParsedFlags.CheckMode = true
	ts := mustDecodeTasks(t, `
- !assert
  that: "false"
  msg: blocked
  save: check
  and: {errors: abort}
- !echo {msg: unreachable, save: later}
`)
	if err := ts.Run(t.Context(), rs); err == nil {
		t.Fatal("Run succeeded, want abort")
	}
	rs.Stop()
	var failures int
	for host, vars := range rs.Runtime {
		if _, ok := vars["later"]; ok {
			t.Errorf("%s continued after abort", host)
		}
		if result, ok := vars["check"].(map[string]any); ok {
			failures++
			if result["failed"] != true || result["changed"] != false || len(taskFailedEventsFor(sink, host)) != 1 {
				t.Errorf("%s: inconsistent assertion failure: %v", host, result)
			}
		}
	}
	if failures == 0 {
		t.Error("no assertion failure saved")
	}
}

// TestAndErrorsIgnoreNeverMasksAConnectionFailure proves D13's "connection
// ... errors cannot be ignored or hidden by reporting": and.errors only
// ever stamps a disposition onto a Failed response the module itself
// returned (internal/engine/runner.go), never a Go error from Prepare's
// dial, so a bad connection drops its host regardless of policy.
func TestAndErrorsIgnoreNeverMasksAConnectionFailure(t *testing.T) {
	sink := &collectSink{}
	rs := unreachableRunState(t, sink)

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

// Cancelling the peers of an aborting host makes their current tasks fail
// too. The final error must still name the task that aborted the run.
func TestAbortErrorNamesAbortingTask(t *testing.T) {
	started := filepath.Join(t.TempDir(), "started")
	rs := newTestRunState(t, &collectSink{}, "bad", "peer")
	rs.Status.PlayExecutionOrder = engine.HostOrder
	rs.ParsedFlags.Forks = 2
	for host, vars := range rs.Status.HostVariables {
		vars["label"] = host
		vars["started"] = started
	}
	ts := mustDecodeTasks(t, `
- !shell
  name: interrupted
  cmd: 'touch {{ .started }}; exec sleep 30'
  with: {condition: 'eq .label "peer"'}
- !shell
  name: wait for peer
  cmd: 'until test -e {{ .started }}; do sleep 0.01; done'
- !fail
  name: culprit
  and: {errors: abort}
`)
	err := ts.Run(t.Context(), rs)
	rs.Stop()
	var no_hosts *NoLiveHostsError
	if !errors.As(err, &no_hosts) {
		t.Fatalf("Run = %v, want *NoLiveHostsError", err)
	}
	if no_hosts.Task != "culprit" {
		t.Errorf("Run error names %q, want %q", no_hosts.Task, "culprit")
	}
}
