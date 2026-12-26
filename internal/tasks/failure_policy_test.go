package tasks

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/tasks/modules"
)

func TestFailurePolicy(t *testing.T) {
	// The first task fails on the bad host alone.
	for _, tt := range []struct {
		name        string
		doc         string
		wantLive    []string
		wantIgnored bool
		wantMessage string
	}{
		{
			name: "shell default",
			doc: `
- !shell
  cmd: 'test "{{ .label }}" != "bad"'
  save: result
- !shell {cmd: "true", save: later}
`,
			wantLive: []string{"good"},
		},
		{
			name: "fail ignore",
			doc: `
- !fail
  msg: deployment disabled
  with: {condition: 'eq .label "bad"'}
  save: result
  and: {errors: ignore}
- !shell {cmd: "true", save: later}
`,
			wantLive:    []string{"bad", "good"},
			wantIgnored: true,
			wantMessage: "deployment disabled",
		},
		{
			name: "assert abort",
			doc: `
- !assert
  that: 'eq .label "good"'
  save: result
  and: {errors: abort}
- !shell {cmd: "true", save: later}
`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sink := &eventSinkSpy{}
			rs := newTestRunState(t, sink, "good", "bad")
			for host, vars := range rs.Status.HostVariables {
				vars["label"] = host
			}
			ts := mustDecodeTasks(t, tt.doc)

			err := ts.Run(t.Context(), rs)
			rs.Stop()

			var no_hosts *NoLiveHostsError
			if len(tt.wantLive) == 0 && !errors.As(err, &no_hosts) {
				t.Errorf("Run = %v, want *NoLiveHostsError", err)
			}
			if len(tt.wantLive) != 0 && err != nil {
				t.Errorf("Run = %v, want nil", err)
			}
			for host, vars := range rs.Status.HostVariables {
				live := slices.Contains(tt.wantLive, host)
				_, dropped := rs.Status.FailedHosts[host]
				_, continued := vars["later"]
				if dropped == live || continued != live {
					t.Errorf("%s: dropped=%t continued=%t, want live=%t", host, dropped, continued, live)
				}
			}
			result, _ := rs.Status.HostVariables["bad"]["result"].(map[string]any)
			if result["failed"] != true {
				t.Errorf("bad result = %v, want a saved failure", result)
			}
			failed := taskFailedEventsFor(sink, "bad")
			if len(failed) != 1 || failed[0].Ignored != tt.wantIgnored {
				t.Fatalf("failures = %+v, want one with ignored=%t", failed, tt.wantIgnored)
			}
			if tt.wantMessage != "" && failed[0].Message != tt.wantMessage {
				t.Errorf("message = %q, want %q", failed[0].Message, tt.wantMessage)
			}
		})
	}

	t.Run("abort in check mode", func(t *testing.T) {
		sink := &eventSinkSpy{}
		rs := newTestRunState(t, sink, "good", "bad")
		rs.ParsedFlags.CheckMode = true
		for host, vars := range rs.Status.HostVariables {
			vars["label"] = host
		}
		ts := mustDecodeTasks(t, `
- !assert
  that: 'eq .label "good"'
  save: check
  and: {errors: abort}
- !echo {msg: unreachable, save: later}
`)

		err := ts.Run(t.Context(), rs)
		rs.Stop()

		var no_hosts *NoLiveHostsError
		if !errors.As(err, &no_hosts) {
			t.Errorf("Run = %v, want *NoLiveHostsError", err)
		}
		for host, vars := range rs.Status.HostVariables {
			if _, ok := vars["later"]; ok {
				t.Errorf("%s continued after the abort", host)
			}
		}
		result, _ := rs.Status.HostVariables["bad"]["check"].(map[string]any)
		if result["failed"] != true || result["changed"] != false {
			t.Errorf("bad result = %v, want failed and unchanged", result)
		}
		if failed := taskFailedEventsFor(sink, "bad"); len(failed) != 1 {
			t.Errorf("failures = %+v, want one", failed)
		}
	})

	t.Run("connection failure", func(t *testing.T) {
		sink := &eventSinkSpy{}
		rs := unreachableRunState(t, sink)
		task := &Task{Name: "connect", Module: matchedModuleStub{}, And: &modules.And{Errors: modules.ErrorsIgnore}}

		err := task.Run(t.Context(), rs)
		rs.Stop()

		var no_hosts *NoLiveHostsError
		if !errors.As(err, &no_hosts) {
			t.Errorf("Run = %v, want *NoLiveHostsError despite ignored errors", err)
		}
		var connect_failures int
		for _, e := range sink.events() {
			if _, ok := e.(events.HostConnectFailed); ok {
				connect_failures++
			}
		}
		if connect_failures != 1 {
			t.Errorf("connection failures = %d, want 1", connect_failures)
		}
		if failed := taskFailedEventsFor(sink, "unreachable"); len(failed) != 0 {
			t.Errorf("task failures = %+v, want none", failed)
		}
	})

	t.Run("ignored query failure", func(t *testing.T) {
		sink := &eventSinkSpy{}
		rs := newTestRunState(t, sink, "solo")
		failure := &exchange.TaskResponse{Type: exchange.Failed, Message: "unreadable"}
		task := &Task{Module: queryStub{failure: failure}, Save: "result", And: &modules.And{Errors: modules.ErrorsIgnore}}

		err := task.Run(t.Context(), rs)
		rs.Stop()

		if err != nil || len(rs.Status.FailedHosts) != 0 {
			t.Errorf("Run = %v, failed hosts = %v, want the host kept", err, rs.Status.FailedHosts)
		}
		result, _ := rs.Status.HostVariables["solo"]["result"].(map[string]any)
		if result["failed"] != true {
			t.Errorf("result = %v, want a saved failure", result)
		}
		if failed := taskFailedEventsFor(sink, "solo"); len(failed) != 1 || !failed[0].Ignored || failed[0].Message != "unreadable" {
			t.Errorf("failures = %+v, want one ignored with the query's message", failed)
		}
	})

	t.Run("report hides failure", func(t *testing.T) {
		sink := &eventSinkSpy{}
		rs := newTestRunState(t, sink, "solo")
		ts := mustDecodeTasks(t, `- !shell {cmd: exit 7, report: {failed: false}, save: result}`)

		err := ts.Run(t.Context(), rs)
		rs.Stop()

		if err != nil {
			t.Errorf("Run = %v, want nil", err)
		}
		if len(rs.Status.FailedHosts) != 0 {
			t.Errorf("failed hosts = %v, want none", rs.Status.FailedHosts)
		}
		result, _ := rs.Status.HostVariables["solo"]["result"].(map[string]any)
		if result["failed"] != false || result["rc"] != 7 {
			t.Errorf("result = %v, want exit code 7 accepted", result)
		}
		if failed := taskFailedEventsFor(sink, "solo"); len(failed) != 0 {
			t.Errorf("failures = %+v, want none", failed)
		}
	})

	// Cancelling the peers of an aborting host makes their current tasks fail
	// too. The final error must still name the task that aborted the run.
	t.Run("aborting task named", func(t *testing.T) {
		started := filepath.Join(t.TempDir(), "started")
		rs := newTestRunState(t, &eventSinkSpy{}, "bad", "peer")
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
  cmd: 'for i in $(seq 1000); do test -e {{ .started }} && exit; sleep 0.01; done; exit 1'
- !fail
  name: culprit
  and: {errors: abort}
`)

		err := ts.Run(t.Context(), rs)

		var no_hosts *NoLiveHostsError
		if !errors.As(err, &no_hosts) {
			t.Fatalf("Run = %v, want *NoLiveHostsError", err)
		}
		if no_hosts.Task != "culprit" {
			t.Errorf("Run error names %q, want culprit", no_hosts.Task)
		}
	})
}
