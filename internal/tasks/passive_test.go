// Tests for passive dispatch (D2, D38): a connection-free control module
// never dials a target and is dispatched in full even under --check,
// since there is no managed remote state for check mode to protect.

package tasks

import (
	"context"
	"path/filepath"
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
	rs := newTestRunState(t, sink, "unreachable")
	host := rs.Status.Hosts["unreachable"]
	host.Variables["gear_connection"] = "ssh"
	host.Variables["gear_ssh_private_key"] = filepath.Join(t.TempDir(), "missing")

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

// TestPassiveModuleDispatchesUnderCheckMode proves D38's other half for
// control modules: --check still calls the module's write method and
// reports the real outcome, not a synthesised preview.
func TestPassiveModuleDispatchesUnderCheckMode(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")
	rs.ParsedFlags.CheckMode = true

	m := &passiveModule{verdict: exchange.NeedsModification, resp: exchange.Modified}
	task := &Task{Name: "set x", Module: m}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}
	rs.Stop()

	var statuses, previews int
	for _, e := range sink.events() {
		switch ev := e.(type) {
		case events.TaskStatus:
			statuses++
			if ev.Verdict != events.VerdictChanged {
				t.Fatalf("TaskStatus.Verdict = %v, want VerdictChanged - the module really ran", ev.Verdict)
			}
		case events.TaskCheckStatus:
			previews++
		}
	}
	if statuses != 1 || previews != 0 {
		t.Fatalf("statuses=%d previews=%d, want 1/0 - a passive module's result is real, not a preview", statuses, previews)
	}
}

// TestGearCheckModeVarBoundInBothModes proves gear_check_mode (D38) is
// always present as a boolean, in a normal run as much as under --check.
func TestGearCheckModeVarBoundInBothModes(t *testing.T) {
	for _, checkMode := range []bool{false, true} {
		sink := &collectSink{}
		rs := newTestRunState(t, sink, "localhost")
		rs.ParsedFlags.CheckMode = checkMode

		recorder := &recordingModule{}
		task := &Task{Name: "whoami", Module: recorder}
		if err := task.Run(t.Context(), rs); err != nil {
			t.Fatalf("checkMode=%v: Task.Run: %v", checkMode, err)
		}
		if len(recorder.queried) != 1 {
			t.Fatalf("checkMode=%v: module queried %d times, want 1", checkMode, len(recorder.queried))
		}
		if got := recorder.queried[0]["gear_check_mode"]; got != checkMode {
			t.Fatalf("checkMode=%v: vars[gear_check_mode] = %v, want %v", checkMode, got, checkMode)
		}
	}
}
