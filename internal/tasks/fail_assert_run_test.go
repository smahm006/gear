// Tests for !fail and !assert driven through Tasks.Run the same way a
// real playbook would reach them (TICKET-023, D23-D24): guarded skips via
// with.condition, default withdrawal, ignore and abort through saved
// outcomes and events, and both modules enforced in check mode without a
// connection or reported change.

package tasks

import (
	"testing"

	"github.com/smahm006/gear/internal/events"
)

func TestFailWithdrawsTheHostByDefault(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "good", "bad")
	rs.Status.HostVariables["good"]["label"] = "good"
	rs.Status.HostVariables["bad"]["label"] = "bad"

	ts, err := decodeTasks(t, ""+
		"- !fail\n  name: first\n  msg: 'deployment disabled'\n  save: result\n  with:\n    condition: eq .label \"bad\"\n"+
		"- !shell\n  name: second\n  cmd: \"true\"\n  save: result2\n")
	if err != nil {
		t.Fatalf("decodeTasks: %v", err)
	}
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatalf("Tasks.Run: %v, want nil - the surviving host keeps the play going", err)
	}
	rs.Stop()

	if _, ok := rs.Status.FailedHosts["bad"]; !ok {
		t.Fatal("bad should be dropped from the play by the default fail policy")
	}
	if _, ok := rs.Status.FailedHosts["good"]; ok {
		t.Fatal("good should not be dropped - its with.condition skipped the fail task")
	}
	if _, ok := rs.Status.HostVariables["good"]["result2"]; !ok {
		t.Fatal("good should have run the second task")
	}
	if _, ok := rs.Status.HostVariables["bad"]["result2"]; ok {
		t.Fatal("bad left the play - it must never see the second task")
	}
	failed := taskFailedEventsFor(sink, "bad")
	if len(failed) != 1 || failed[0].Ignored || failed[0].Message != "deployment disabled" {
		t.Fatalf("bad's TaskFailed events = %#v, want exactly one, not ignored, with the rendered msg", failed)
	}
}

func TestFailAndErrorsIgnoreKeepsHostInPlay(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "solo")

	ts, err := decodeTasks(t, ""+
		"- !fail\n  name: first\n  save: result\n  and:\n    errors: ignore\n"+
		"- !shell\n  name: second\n  cmd: \"true\"\n  save: result2\n")
	if err != nil {
		t.Fatalf("decodeTasks: %v", err)
	}
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatalf("Tasks.Run: %v, want nil", err)
	}
	rs.Stop()

	if _, ok := rs.Status.FailedHosts["solo"]; ok {
		t.Fatal("an ignored failure must not drop its host from the play")
	}
	result := rs.Status.HostVariables["solo"]["result"].(map[string]interface{})
	if result["failed"] != true {
		t.Fatalf("result[failed] = %v, want true - ignore keeps the failure visible in the save", result["failed"])
	}
	if _, ok := rs.Status.HostVariables["solo"]["result2"]; !ok {
		t.Fatal("solo should still have run the second task - ignore continues execution")
	}
}

func TestFailAndErrorsAbortCancelsEveryHost(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "good", "bad")
	rs.Status.HostVariables["good"]["label"] = "good"
	rs.Status.HostVariables["bad"]["label"] = "bad"

	ts, err := decodeTasks(t, ""+
		"- !fail\n  name: first\n  save: result\n  with:\n    condition: eq .label \"bad\"\n  and:\n    errors: abort\n"+
		"- !shell\n  name: second\n  cmd: \"true\"\n  save: result2\n")
	if err != nil {
		t.Fatalf("decodeTasks: %v", err)
	}
	runErr := ts.Run(t.Context(), rs)
	if _, ok := runErr.(*NoLiveHostsError); !ok {
		t.Fatalf("Tasks.Run = %T: %v, want *NoLiveHostsError - abort drops every host", runErr, runErr)
	}
	rs.Stop()

	if _, ok := rs.Status.FailedHosts["good"]; !ok {
		t.Fatal("good should be dropped too - abort cancels across every host in the play")
	}
	if _, ok := rs.Status.HostVariables["good"]["result2"]; ok {
		t.Fatal("abort must prevent the second task from ever running, even on a host with no failure of its own")
	}
}

func TestFailNeverDialsAndEnforcesUnderCheckMode(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "unreachable")
	host := rs.Status.Hosts["unreachable"]
	host.Variables["gear_connection"] = "ssh"
	host.Variables["gear_ssh_private_key"] = t.TempDir() + "/missing"
	rs.ParsedFlags.CheckMode = true

	ts, err := decodeTasks(t, "- !fail\n  name: t\n  save: result\n")
	if err != nil {
		t.Fatalf("decodeTasks: %v", err)
	}
	runErr := ts.Run(t.Context(), rs)
	if _, ok := runErr.(*NoLiveHostsError); !ok {
		t.Fatalf("Tasks.Run = %T: %v, want *NoLiveHostsError - fail's only host withdraws, it never dials", runErr, runErr)
	}
	rs.Stop()

	for _, e := range sink.events() {
		if _, ok := e.(events.HostConnectFailed); ok {
			t.Errorf("fail must never attempt a connection: %+v", e)
		}
	}
	result := rs.Status.HostVariables["unreachable"]["result"].(map[string]interface{})
	if result["changed"] != false {
		t.Fatalf("result[changed] = %v, want false - fail never reports a change", result["changed"])
	}
	if result["failed"] != true {
		t.Fatalf("result[failed] = %v, want true", result["failed"])
	}
}

func TestAssertWithdrawsTheHostByDefault(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "good", "bad")
	rs.Status.HostVariables["good"]["n"] = 1
	rs.Status.HostVariables["bad"]["n"] = 2

	ts, err := decodeTasks(t, ""+
		"- !assert\n  name: first\n  that: \"eq .n 1\"\n  save: result\n"+
		"- !shell\n  name: second\n  cmd: \"true\"\n  save: result2\n")
	if err != nil {
		t.Fatalf("decodeTasks: %v", err)
	}
	if runErr := ts.Run(t.Context(), rs); runErr != nil {
		t.Fatalf("Tasks.Run: %v, want nil - the surviving host keeps the play going", runErr)
	}
	rs.Stop()

	if _, ok := rs.Status.FailedHosts["bad"]; !ok {
		t.Fatal("bad should be dropped from the play by the default fail policy")
	}
	if _, ok := rs.Status.FailedHosts["good"]; ok {
		t.Fatal("good should not be dropped")
	}
	if _, ok := rs.Status.HostVariables["bad"]["result2"]; ok {
		t.Fatal("bad left the play - it must never see the second task")
	}
}

func TestAssertAndErrorsIgnoreKeepsHostInPlay(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "solo")

	ts, err := decodeTasks(t, ""+
		"- !assert\n  name: first\n  that: \"eq 1 2\"\n  save: result\n  and:\n    errors: ignore\n"+
		"- !shell\n  name: second\n  cmd: \"true\"\n  save: result2\n")
	if err != nil {
		t.Fatalf("decodeTasks: %v", err)
	}
	if runErr := ts.Run(t.Context(), rs); runErr != nil {
		t.Fatalf("Tasks.Run: %v, want nil", runErr)
	}
	rs.Stop()

	if _, ok := rs.Status.FailedHosts["solo"]; ok {
		t.Fatal("an ignored failure must not drop its host from the play")
	}
	if _, ok := rs.Status.HostVariables["solo"]["result2"]; !ok {
		t.Fatal("solo should still have run the second task - ignore continues execution")
	}
}

func TestAssertNeverDialsAndEnforcesUnderCheckMode(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "unreachable")
	host := rs.Status.Hosts["unreachable"]
	host.Variables["gear_connection"] = "ssh"
	host.Variables["gear_ssh_private_key"] = t.TempDir() + "/missing"
	rs.ParsedFlags.CheckMode = true

	ts, err := decodeTasks(t, "- !assert\n  name: t\n  that: \"eq 1 1\"\n  save: result\n")
	if err != nil {
		t.Fatalf("decodeTasks: %v", err)
	}
	if runErr := ts.Run(t.Context(), rs); runErr != nil {
		t.Fatalf("Tasks.Run: %v, want nil - assert never dials and still enforces under --check", runErr)
	}
	rs.Stop()

	for _, e := range sink.events() {
		if _, ok := e.(events.HostConnectFailed); ok {
			t.Errorf("assert must never attempt a connection: %+v", e)
		}
	}
	result := rs.Status.HostVariables["unreachable"]["result"].(map[string]interface{})
	if result["changed"] != false {
		t.Fatalf("result[changed] = %v, want false - a passing assert never reports a change", result["changed"])
	}
	if result["failed"] != false {
		t.Fatalf("result[failed] = %v, want false", result["failed"])
	}
}

func TestAssertAbortInCheckMode(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "one", "two")
	rs.ParsedFlags.CheckMode = true
	ts, err := decodeTasks(t, `
- !assert
  that: "false"
  msg: blocked
  save: check
  and: {errors: abort}
- !echo {msg: unreachable, save: later}
`)
	if err != nil {
		t.Fatal(err)
	}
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
