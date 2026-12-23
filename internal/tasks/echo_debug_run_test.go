// Tests for !echo and !debug driven through Tasks.Run the same way a real
// playbook would reach them (TICKET-022, D22): each module's own distinct
// event, host/play/role/task context preserved under interleaving, no
// connection ever dialed and both still dispatching in full under --check.

package tasks

import (
	"path/filepath"
	"testing"

	"github.com/smahm006/gear/internal/events"
)

func TestEchoPublishesDistinctEventInsteadOfTaskStatus(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")
	rs.Status.HostVariables["localhost"]["env"] = "prod"

	ts, err := decodeTasks(t, "- !echo\n  name: greet\n  msg: 'env is {{ .env }}'\n")
	if err != nil {
		t.Fatalf("decodeTasks: %v", err)
	}
	ts = ts.Scoped("web", nil, nil)
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rs.Stop()

	var echoes []events.TaskEcho
	for _, e := range sink.events() {
		switch ev := e.(type) {
		case events.TaskEcho:
			echoes = append(echoes, ev)
		case events.TaskStatus:
			t.Errorf("echo must not also publish a TaskStatus: %+v", ev)
		}
	}
	if len(echoes) != 1 {
		t.Fatalf("got %d TaskEcho events, want 1: %+v", len(echoes), echoes)
	}
	got := echoes[0]
	if got.Host != "localhost" || got.Role != "web" || got.Task != "greet" {
		t.Errorf("TaskEcho context = %+v, want host=localhost role=web task=greet", got)
	}
	if got.Message != "env is prod" {
		t.Errorf("Message = %q, want %q", got.Message, "env is prod")
	}
}

func TestDebugPublishesDistinctEventWithSelectedVars(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")
	rs.Status.HostVariables["localhost"]["gear_facts"] = map[string]interface{}{"hostname": "web-01"}

	ts, err := decodeTasks(t, "- !debug\n  name: inspect\n  vars: gear_facts.hostname\n")
	if err != nil {
		t.Fatalf("decodeTasks: %v", err)
	}
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rs.Stop()

	var debugs []events.TaskDebug
	for _, e := range sink.events() {
		if ev, ok := e.(events.TaskDebug); ok {
			debugs = append(debugs, ev)
		}
	}
	if len(debugs) != 1 {
		t.Fatalf("got %d TaskDebug events, want 1: %+v", len(debugs), debugs)
	}
	if debugs[0].Vars["gear_facts.hostname"] != "web-01" {
		t.Errorf(`Vars["gear_facts.hostname"] = %v, want "web-01"`, debugs[0].Vars["gear_facts.hostname"])
	}
}

func TestDebugRejectsUndefinedPathAsTaskFailure(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")

	ts, err := decodeTasks(t, "- !debug\n  vars: missing.path\n")
	if err != nil {
		t.Fatalf("decodeTasks: %v", err)
	}
	if err := ts.Run(t.Context(), rs); err == nil {
		t.Fatal("Run: want an error for an undefined debug selector")
	}
	rs.Stop()

	for _, e := range sink.events() {
		if _, ok := e.(events.TaskDebug); ok {
			t.Errorf("an undefined path must fail the task, not publish TaskDebug: %+v", e)
		}
	}
}

// TestEchoAndDebugNeverDial proves D2/D22: a host whose connection would
// fail to dial still runs echo and debug cleanly, because passive
// dispatch never reaches the connection at all.
func TestEchoAndDebugNeverDial(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "unreachable")
	host := rs.Status.Hosts["unreachable"]
	host.Variables["gear_connection"] = "ssh"
	host.Variables["gear_ssh_private_key"] = filepath.Join(t.TempDir(), "missing")

	ts, err := decodeTasks(t, "- !echo\n  msg: hi\n- !debug\n")
	if err != nil {
		t.Fatalf("decodeTasks: %v", err)
	}
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v, want success - neither module ever dials", err)
	}
	rs.Stop()

	for _, e := range sink.events() {
		if _, ok := e.(events.HostConnectFailed); ok {
			t.Errorf("echo/debug must never attempt a connection: %+v", e)
		}
	}
}

// TestEchoAndDebugDispatchInFullUnderCheckMode proves D2/D22/D38: a
// passive module's response never carries CheckMode, so --check never
// suppresses its own distinct event.
func TestEchoAndDebugDispatchInFullUnderCheckMode(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")
	rs.ParsedFlags.CheckMode = true

	ts, err := decodeTasks(t, "- !echo\n  msg: hi\n- !debug\n")
	if err != nil {
		t.Fatalf("decodeTasks: %v", err)
	}
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run under --check: %v", err)
	}
	rs.Stop()

	var sawEcho, sawDebug bool
	for _, e := range sink.events() {
		switch e.(type) {
		case events.TaskEcho:
			sawEcho = true
		case events.TaskDebug:
			sawDebug = true
		case events.TaskCheckStatus:
			t.Errorf("a passive module's response must never be previewed as a check status: %+v", e)
		}
	}
	if !sawEcho || !sawDebug {
		t.Errorf("sawEcho=%v sawDebug=%v, want both true under --check", sawEcho, sawDebug)
	}
}
