package tasks

import (
	"testing"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/events"
)

func TestEchoPublishesDistinctEventInsteadOfTaskStatus(t *testing.T) {
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "localhost")
	rs.Status.HostVariables["localhost"]["env"] = "prod"

	ts := mustDecodeTasks(t, "- !echo\n  name: greet\n  msg: 'env is {{ .env }}'\n")
	ts = ts.Scoped("web", nil, nil, nil, nil)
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
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "localhost")
	rs.Status.HostVariables["localhost"]["gear_facts"] = map[string]interface{}{"hostname": "web-01"}

	ts := mustDecodeTasks(t, "- !debug\n  name: inspect\n  vars: gear_facts.hostname\n")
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
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "localhost")

	ts := mustDecodeTasks(t, "- !debug\n  vars: missing.path\n")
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

func TestPresentationFinalOutcomes(t *testing.T) {
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "one", "two")
	rs.Status.PlayExecutionOrder = engine.HostOrder
	ts := mustDecodeTasks(t, `
- !debug {name: inspect, vars: item, with: {items: [1, 2]}}
- !echo {msg: ok, report: {changed: true}}
- !echo {msg: hidden, with: {condition: "false"}}
- !debug {msg: private, report: {failed: true}, and: {errors: ignore}}
- !echo {msg: bad, report: {failed: true}, and: {errors: ignore}}
`)
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatal(err)
	}
	rs.Stop()
	tally := events.NewTally()
	var banner bool
	for _, event := range sink.events() {
		tally.Handle(events.Envelope{Event: event})
		switch e := event.(type) {
		case events.TaskFailed:
			if !e.Ignored || e.Message == "private" {
				t.Errorf("unexpected failure = %+v", e)
			}
		case events.TaskBanner:
			if e.Task == "inspect" {
				banner = e.Debug
			}
		case events.TaskDebug:
			if e.Iteration == 0 || e.Vars["item"] != e.Iteration {
				t.Errorf("debug iteration = %+v", e)
			}
		case events.TaskEcho:
			if e.Message != "ok" {
				t.Errorf("unexpected echo = %+v", e)
			}
		}
	}
	if !banner {
		t.Error("missing debug banner marker")
	}
	for _, host := range []string{"one", "two"} {
		want := events.HostCounts{OK: 2, Changed: 1, Skipped: 1, Failed: 2}
		if got := tally.Counts()[host]; got != want {
			t.Errorf("counts[%q] = %+v, want %+v", host, got, want)
		}
	}
}
