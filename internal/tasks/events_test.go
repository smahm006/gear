package tasks

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/secrets"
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

	t.Run("wrapped connection failure", func(t *testing.T) {
		sink := &eventSinkSpy{}
		bus := events.New(secrets.NewRegistry())
		bus.Subscribe(sink)
		cause := errors.New("dial")
		var failure error = &connectError{cause}

		publishOutcome(bus, engine.TaskOutcome{Err: fmt.Errorf("prepare: %w", failure)})
		bus.Close()
		bus.Run()

		got := sink.events()
		if len(got) != 1 || got[0] != (events.HostConnectFailed{Err: cause}) {
			t.Errorf("events = %#v, want one HostConnectFailed with dial error", got)
		}
	})
}

// Nothing below registers a "leak" string as a secret, so only suppression can
// keep one out of the events.
func TestSensitiveOutput(t *testing.T) {
	t.Run("module payloads", func(t *testing.T) {
		stubDiscovery(t)
		sink := &eventSinkSpy{}
		rs := newTestRunState(t, sink, "localhost")
		ts := mustDecodeTasks(t, `
- !block
  output: {sensitive: true}
  tasks:
    - !shell {cmd: ": leak-command; echo leak-stdout; echo shown-stderr >&2"}
    - !shell {cmd: ": leak-command; echo shown-ignored >&2; exit 3", and: {errors: ignore}}
    - !echo {msg: leak-echo}
    - !debug {msg: leak-debug}
    - !set {vars: {chosen: 4242}}
    - !debug {vars: chosen}
    - !facts {gather: hostname}
    - !assert {that: 'eq "a" "leak-condition"', msg: leak-assert, and: {errors: ignore}}
    - !fail {msg: leak-fail, and: {errors: ignore}}
    - !echo {msg: leak-rejected, report: {failed: true}, and: {errors: ignore}}
`).Scoped("", nil, nil, nil, nil)

		err := ts.Run(t.Context(), rs)
		rs.Stop()

		if err != nil {
			t.Fatal(err)
		}
		shown := fmt.Sprintf("%+v", sink.events())
		for _, payload := range []string{"leak", "4242", "web01"} {
			if strings.Contains(shown, payload) {
				t.Errorf("events show %q: %s", payload, shown)
			}
		}
		var stderr []string
		var codes []int
		var named bool
		for _, event := range sink.events() {
			switch e := event.(type) {
			case events.TaskStatus:
				if e.Stderr != "" {
					stderr, codes = append(stderr, e.Stderr), append(codes, e.RC)
				}
			case events.TaskFailed:
				if e.Stderr != "" {
					stderr, codes = append(stderr, e.Stderr), append(codes, e.RC)
					if e.Command == "" {
						t.Error("failed shell has no command marker, so renderers omit its exit code")
					}
				}
			case events.TaskDebug:
				_, chosen := e.Vars["chosen"]
				named = named || chosen
			}
		}
		if !slices.Equal(stderr, []string{"shown-stderr\n", "shown-ignored\n"}) || !slices.Equal(codes, []int{0, 3}) {
			t.Errorf("stderr = %q with codes %v, want both streams with codes [0 3]", stderr, codes)
		}
		if !named {
			t.Error("debug lost the selected variable name")
		}
	})

	t.Run("previews and handlers", func(t *testing.T) {
		sink := &eventSinkSpy{}
		rs := newTestRunState(t, sink, "localhost")
		rs.ParsedFlags.CheckMode = true
		handlers := mustDecodeTasks(t, `
- !block
  with: {subscribe: update}
  output: {sensitive: true}
  tasks:
    - !shell {cmd: ": leak-handler"}
    - !echo {msg: leak-handler}
`).Scoped("", nil, nil, nil, nil)
		ts := mustDecodeTasks(t, `
- !shell {cmd: ": shown-trigger", and: {notify: update}}
- !shell {cmd: ": leak-preview", output: {sensitive: true}}
`).Scoped("", nil, nil, nil, handlers)

		err := ts.Run(t.Context(), rs)
		rs.Stop()

		if err != nil {
			t.Fatal(err)
		}
		shown := fmt.Sprintf("%+v", sink.events())
		if strings.Contains(shown, "leak") || !strings.Contains(shown, "shown-trigger") {
			t.Errorf("events = %s, want only the ordinary trigger's command", shown)
		}
	})

	for _, tt := range []struct{ name, doc string }{
		{name: "report error", doc: `
- !echo {msg: leak-value, output: {sensitive: true}, report: {failed: 'eq (int .msg) 1'}}
`},
		{name: "block report error", doc: `
- !block
  save: outer
  report: {failed: 'eq (int .results.inner.msg) 1'}
  tasks:
    - !echo {msg: leak-value, output: {sensitive: true}, save: inner}
`},
		{name: "loop error", doc: `
- !set {vars: {entries: [leak-key, leak-key]}, output: {sensitive: true}}
- !echo {msg: hi, with: {items: entries, key: item}, output: {sensitive: true}}
`},
		{name: "notification error", doc: `
- !shell {cmd: "true", and: {notify: '{{ "leak-target" }}'}, output: {sensitive: true}}
`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sink := &eventSinkSpy{}
			rs := newTestRunState(t, sink, "localhost")
			ts := mustDecodeTasks(t, tt.doc).Scoped("", nil, nil, nil, nil)

			err := ts.Run(t.Context(), rs)
			rs.Stop()

			if err == nil {
				t.Fatal("Run succeeded, want the task to fail")
			}
			shown := fmt.Sprintf("%+v", sink.events())
			// The loop case registers its keys, so look for the marker too.
			if strings.Contains(shown, "leak") || strings.Contains(shown, "********") || !strings.Contains(shown, errWithheld.Error()) {
				t.Errorf("events = %s, want the error withheld", shown)
			}
		})
	}
}
