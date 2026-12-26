package tasks

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/events"
)

func TestPresentationEvents(t *testing.T) {
	t.Run("echo context", func(t *testing.T) {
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
	})

	t.Run("masked copies", func(t *testing.T) {
		sink := &eventSinkSpy{}
		rs := newTestRunState(t, sink, "localhost")
		rs.Secrets.Register("demo-token")
		ts := mustDecodeTasks(t, `
- !set {vars: {nested: {list: [demo-token]}}}
- !debug {vars: nested}
- !echo {msg: "{{ index .nested.list 0 }}", save: said}
`)

		err := ts.Run(t.Context(), rs)
		rs.Stop()

		if err != nil {
			t.Fatal(err)
		}
		if shown := fmt.Sprintf("%+v", sink.events()); strings.Contains(shown, "demo-token") {
			t.Errorf("events leak: %s", shown)
		}
		saved := rs.Runtime["localhost"]
		if got := saved["nested"].(map[string]any)["list"].([]any)[0]; got != "demo-token" {
			t.Errorf("saved list entry = %v, want the original", got)
		}
		if got := saved["said"].(map[string]any)["msg"]; got != "demo-token" {
			t.Errorf("saved msg = %v, want the original", got)
		}
	})

	t.Run("final outcomes", func(t *testing.T) {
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

		err := ts.Run(t.Context(), rs)
		rs.Stop()

		if err != nil {
			t.Fatal(err)
		}
		tally := events.NewTally()
		var banner bool
		debugged := map[string][]any{}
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
				debugged[e.Host] = append(debugged[e.Host], e.Vars["item"])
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
			if got := debugged[host]; !slices.Equal(got, []any{1, 2}) {
				t.Errorf("debugged[%q] = %v, want [1 2]", host, got)
			}
		}
	})
}
