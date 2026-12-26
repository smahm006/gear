package tasks

import (
	"errors"
	"slices"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/exchange"
)

func TestPassiveTasks(t *testing.T) {
	t.Run("absent connection", func(t *testing.T) {
		sink := &eventSinkSpy{}
		rs := unreachableRunState(t, sink)
		m := &passiveModule{verdict: exchange.NeedsModification, resp: exchange.Modified}
		task := &Task{Name: "set x", Module: m}

		err := task.Run(t.Context(), rs)
		rs.Stop()

		if err != nil {
			t.Fatalf("Task.Run: %v", err)
		}
		for _, e := range sink.events() {
			if _, ok := e.(events.HostConnectFailed); ok {
				t.Fatal("got a HostConnectFailed event - a passive module must never dial its target")
			}
		}
		if len(m.conns) == 0 {
			t.Fatal("module was never called")
		}
		for _, conn := range m.conns {
			if _, ok := conn.(*connection.Absent); !ok {
				t.Fatalf("module called with %T, want *connection.Absent", conn)
			}
		}
	})

	for _, tc := range []struct {
		name, doc      string
		failed         bool
		greeting       string
		echoes, debugs int
	}{
		{name: "set", doc: "- !set {vars: {greeting: hi}, save: result}", greeting: "hi"},
		{name: "assert", doc: `- !assert {that: "eq 1 1", save: result}`},
		{name: "fail", doc: "- !fail {save: result}", failed: true},
		{name: "presentation", doc: "- !echo {msg: hi, save: result}\n- !debug", echoes: 1, debugs: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sink := &eventSinkSpy{}
			rs := unreachableRunState(t, sink)
			rs.ParsedFlags.CheckMode = true
			ts := mustDecodeTasks(t, tc.doc)

			err := ts.Run(t.Context(), rs)
			rs.Stop()

			var no_hosts *NoLiveHostsError
			if (tc.failed && !errors.As(err, &no_hosts)) || (!tc.failed && err != nil) {
				t.Fatalf("Run = %v, want host withdrawal = %t", err, tc.failed)
			}
			vars := rs.Status.HostVariables["unreachable"]
			result, _ := vars["result"].(map[string]any)
			if result["changed"] != false || result["failed"] != tc.failed || result["skipped"] != false {
				t.Errorf("result = %v, want unchanged execution with failed=%t", result, tc.failed)
			}
			if tc.greeting != "" && vars["greeting"] != tc.greeting {
				t.Errorf("greeting = %v, want %q", vars["greeting"], tc.greeting)
			}
			var echoes, debugs int
			for _, event := range sink.events() {
				switch event.(type) {
				case events.HostConnectFailed, events.TaskCheckStatus:
					t.Errorf("unexpected event %T: %+v", event, event)
				case events.TaskEcho:
					echoes++
				case events.TaskDebug:
					debugs++
				}
			}
			if echoes != tc.echoes || debugs != tc.debugs {
				t.Errorf("echoes=%d debugs=%d, want %d and %d", echoes, debugs, tc.echoes, tc.debugs)
			}
		})
	}

	for _, tc := range []struct {
		name, doc string
		failures  []string
	}{
		{
			name:     "invalid parameter never dials",
			doc:      "- !shell {cmd: 'echo hunter2 {{ .missing }}'}",
			failures: []string{`shell: failed to resolve parameter "cmd": undefined variable "missing"`},
		},
		{name: "false condition never evaluates", doc: "- !shell {cmd: '{{ .missing }}', with: {condition: 'false'}}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sink := &eventSinkSpy{}
			rs := unreachableRunState(t, sink)
			ts := mustDecodeTasks(t, tc.doc)

			_ = ts.Run(t.Context(), rs)
			rs.Stop()

			var failures []string
			for _, event := range sink.events() {
				switch e := event.(type) {
				case events.HostConnectFailed:
					t.Errorf("dialled the target: %v", e.Err)
				case events.TaskFailed:
					failures = append(failures, e.Message)
				}
			}
			if !slices.Equal(failures, tc.failures) {
				t.Errorf("failures = %q, want %q", failures, tc.failures)
			}
		})
	}
}
