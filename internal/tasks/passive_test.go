// Tests for passive dispatch (D2, D38): a connection-free control module
// never dials a target and is dispatched in full even under --check,
// since there is no managed remote state for check mode to protect.

package tasks

import (
	"context"
	"errors"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/tasks/exchange"
)

// passiveModule is a connection-free fake: it reports a fixed verdict and
// response and records every connection it was handed, so a test can
// prove tasks.Task never dials a target for it.
type passiveModule struct {
	verdict exchange.Request
	resp    exchange.Response
	conns   []connection.Connection
}

func (m *passiveModule) Passive() bool { return true }

func (m *passiveModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	m.conns = append(m.conns, conn)
	return &exchange.TaskRequest{Type: m.verdict}, nil
}

func (m *passiveModule) act(conn connection.Connection) (*exchange.TaskResponse, error) {
	m.conns = append(m.conns, conn)
	resp := exchange.NewTaskResponse()
	resp.Type = m.resp
	return resp, nil
}

func (m *passiveModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act(conn)
}
func (m *passiveModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act(conn)
}
func (m *passiveModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act(conn)
}
func (m *passiveModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act(conn)
}

// TestPassiveModuleNeverDialsEvenWhenTargetWouldFail proves a passive
// module's host never reaches Connect at all (D2): the host's target is
// configured to fail immediately if dialed, yet the task still succeeds.
func TestPassiveModuleNeverDialsEvenWhenTargetWouldFail(t *testing.T) {
	sink := &collectSink{}
	rs := unreachableRunState(t, sink)

	m := &passiveModule{verdict: exchange.NeedsModification, resp: exchange.Modified}
	task := &Task{Name: "set x", Module: m}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}
	rs.Stop()

	for _, e := range sink.events() {
		if _, ok := e.(events.HostConnectFailed); ok {
			t.Fatal("got a HostConnectFailed event - a passive module must never dial its target")
		}
	}
	for _, conn := range m.conns {
		if _, ok := conn.(*connection.Absent); !ok {
			t.Fatalf("module called with %T, want *connection.Absent", conn)
		}
	}
}

func TestPassiveControlsNeverDial(t *testing.T) {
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
		for _, mode := range []string{"apply", "check"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				sink := &collectSink{}
				rs := unreachableRunState(t, sink)
				rs.ParsedFlags.CheckMode = mode == "check"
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
	}
}
