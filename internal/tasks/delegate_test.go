// Tests for with.delegate_to (D10): resolution against the whole
// inventory, gear_delegate_host scoped to one operation, and D35's
// target admission serializing ordinary and delegated work sharing one
// target.

package tasks

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook/state"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/tasks/modules"
)

// addDelegateHost declares host in rs's whole inventory only - never in
// this play's own live host set - the "excluded host" case D10 requires
// delegate_to to still reach.
func addDelegateHost(rs *state.RunState, name string) {
	h := inventory.NewHost(name)
	h.Variables["gear_connection"] = "local"
	rs.Inventory.Hosts[name] = h
}

func TestResolveTargetNoDelegateReturnsOwn(t *testing.T) {
	rs := newTestRunState(t, &collectSink{}, "origin")
	own := rs.ConnectionCache.For(rs.Inventory.Hosts["origin"])

	task := &Task{}
	target, delegate, err := task.resolveTarget(rs, own, map[string]any{})
	if err != nil {
		t.Fatalf("resolveTarget: %v", err)
	}
	if target != own || delegate != "" {
		t.Fatalf("got target=%p delegate=%q, want own target and no delegate", target, delegate)
	}
}

func TestResolveTargetLiteralDelegate(t *testing.T) {
	rs := newTestRunState(t, &collectSink{}, "origin")
	addDelegateHost(rs, "worker")
	own := rs.ConnectionCache.For(rs.Inventory.Hosts["origin"])

	task := &Task{With: &modules.With{DelegateTo: "worker"}}
	target, delegate, err := task.resolveTarget(rs, own, map[string]any{})
	if err != nil {
		t.Fatalf("resolveTarget: %v", err)
	}
	if delegate != "worker" {
		t.Fatalf("delegate = %q, want worker", delegate)
	}
	if target == own {
		t.Fatal("resolveTarget returned origin's own target, want worker's")
	}
	if target != rs.ConnectionCache.For(rs.Inventory.Hosts["worker"]) {
		t.Fatal("resolveTarget did not return the cached target for worker")
	}
}

func TestResolveTargetTemplatedDelegate(t *testing.T) {
	rs := newTestRunState(t, &collectSink{}, "origin")
	addDelegateHost(rs, "worker-2")

	task := &Task{With: &modules.With{DelegateTo: "{{ .target }}"}}
	target, delegate, err := task.resolveTarget(rs, nil, map[string]any{"target": "worker-2"})
	if err != nil {
		t.Fatalf("resolveTarget: %v", err)
	}
	if delegate != "worker-2" {
		t.Fatalf("delegate = %q, want worker-2", delegate)
	}
	if target != rs.ConnectionCache.For(rs.Inventory.Hosts["worker-2"]) {
		t.Fatal("templated delegate_to resolved to the wrong cached target")
	}
}

func TestResolveTargetLocalAliasNeedsNoExtraFlag(t *testing.T) {
	rs := newTestRunState(t, &collectSink{}, "origin")
	addDelegateHost(rs, "local-worker") // gear_connection: local, like any other host

	task := &Task{With: &modules.With{DelegateTo: "local-worker"}}
	_, delegate, err := task.resolveTarget(rs, nil, map[string]any{})
	if err != nil {
		t.Fatalf("resolveTarget: %v - a local alias must resolve with no extra flag (D10)", err)
	}
	if delegate != "local-worker" {
		t.Fatalf("delegate = %q, want local-worker", delegate)
	}
}

func TestResolveTargetUnknownHostFails(t *testing.T) {
	rs := newTestRunState(t, &collectSink{}, "origin")

	task := &Task{With: &modules.With{DelegateTo: "ghost"}}
	_, _, err := task.resolveTarget(rs, nil, map[string]any{})
	var unknown *UnknownDelegateError
	if !errors.As(err, &unknown) || unknown.Name != "ghost" {
		t.Fatalf("resolveTarget err = %v, want *UnknownDelegateError{Name: \"ghost\"}", err)
	}
}

func TestPrepareScopesGearDelegateHostToOneOperation(t *testing.T) {
	rs := newTestRunState(t, &collectSink{}, "origin")
	addDelegateHost(rs, "worker")
	m := &recordingModule{}
	ts := Tasks{{Module: m, With: &modules.With{DelegateTo: "worker"}}, {Module: m}}
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatal(err)
	}
	if len(m.queried) != 2 {
		t.Fatalf("queries = %d, want 2", len(m.queried))
	}
	if got := m.queried[0]["gear_delegate_host"]; got != "worker" {
		t.Errorf("delegate = %v, want worker", got)
	}
	if _, ok := m.queried[1]["gear_delegate_host"]; ok {
		t.Error("delegate leaked into next task")
	}
}

func TestDelegateUnknownTargetFailsOnlyThatHost(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "origin", "plain")
	// delegate_to is templated per host: "origin" names an inventory host
	// that does not exist; "plain" delegates to itself, which must
	// behave exactly like no delegation at all.
	rs.Status.HostVariables["origin"]["target_name"] = "ghost"
	rs.Status.HostVariables["plain"]["target_name"] = "plain"

	task := &Task{Name: "deploy", Module: matchedModule{}, With: &modules.With{DelegateTo: "{{ .target_name }}"}}
	err := task.Run(t.Context(), rs)
	if err != nil {
		t.Fatalf("Task.Run: %v - plain must survive even though origin fails", err)
	}
	if _, ok := rs.Status.FailedHosts["origin"]; !ok {
		t.Fatal("origin must be recorded failed: its delegate_to names an unknown host")
	}
	if _, ok := rs.Status.FailedHosts["plain"]; ok {
		t.Fatal("plain must not fail: it delegates to itself, which is a known host")
	}
}

func TestDelegateFailureAndSaveAreOwnedByTheOriginatingHost(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "origin")
	addDelegateHost(rs, "worker")

	task := &Task{Name: "deploy", Module: &alwaysFailModule{failErr: errors.New("boom")}, With: &modules.With{DelegateTo: "worker"}, Save: "result"}
	err := task.Run(t.Context(), rs)
	var noHosts *NoLiveHostsError
	if !errors.As(err, &noHosts) {
		t.Fatalf("Task.Run = %v, want *NoLiveHostsError - the only play host failed", err)
	}
	if _, ok := rs.Status.FailedHosts["origin"]; !ok {
		t.Fatal("origin must own the failure, even though worker drove the connection")
	}
	if _, ok := rs.Status.FailedHosts["worker"]; ok {
		t.Fatal("worker must never appear in FailedHosts - it was never a play host, only a delegate target")
	}
}

// trackingModule records how many of its own Execute calls are ever
// in flight at once, so a test can prove D35 serializes overlapping
// delegated work against one target rather than merely hoping timing
// happens to avoid an overlap.
type trackingModule struct {
	mu        sync.Mutex
	inside    int
	maxInside int
	delay     time.Duration
}

func (m *trackingModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	return &exchange.TaskRequest{Type: exchange.Execute}, nil
}
func (m *trackingModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *trackingModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *trackingModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *trackingModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	m.mu.Lock()
	m.inside++
	if m.inside > m.maxInside {
		m.maxInside = m.inside
	}
	m.mu.Unlock()
	time.Sleep(m.delay)
	m.mu.Lock()
	m.inside--
	m.mu.Unlock()
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Executed
	return resp, nil
}

func TestDelegateSerializesOverlappingOperationsAgainstOneTarget(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "origin-a", "origin-b")
	addDelegateHost(rs, "shared-worker")
	rs.ParsedFlags.Forks = 4 // wide enough that only target admission, not the forks cap, could serialize the two hosts

	tracker := &trackingModule{delay: 30 * time.Millisecond}
	task := &Task{Name: "deploy", Module: tracker, With: &modules.With{DelegateTo: "shared-worker"}}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}
	if tracker.maxInside != 1 {
		t.Fatalf("max concurrent executions against the shared target = %d, want 1 - two hosts delegating to one target must serialize query through action", tracker.maxInside)
	}
}

func TestImplicitLocalhostDelegate(t *testing.T) {
	rs := newTestRunState(t, &collectSink{}, "origin")
	task := shellReportTask(t, "echo {{ .gear_delegate_host }}", nil)
	task.With = &modules.With{DelegateTo: "localhost"}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatal(err)
	}
	if got := rs.Runtime["origin"]["result"].(map[string]any)["out"]; got != "localhost\n" {
		t.Errorf("delegated output = %q, want localhost", got)
	}
}

func TestPassiveTaskResolvesItsDelegate(t *testing.T) {
	tests := []struct {
		name     string
		delegate string
		wantErr  bool
	}{
		{name: "known host", delegate: "worker"},
		{name: "unknown host", delegate: "missing", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rs := newTestRunState(t, &collectSink{}, "origin", "worker")
			delete(rs.Status.Hosts, "worker")
			ts := mustDecodeTasks(t, "- !echo {msg: \"{{ .gear_delegate_host }}\", save: said, with: {delegate_to: "+tt.delegate+"}}\n")
			err := ts.Run(t.Context(), rs)
			if (err != nil) != tt.wantErr {
				t.Fatalf("Run error = %v, want error = %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if got := rs.Status.HostVariables["origin"]["said"].(map[string]any)["msg"]; got != tt.delegate {
				t.Errorf("msg = %v, want %q", got, tt.delegate)
			}
		})
	}
}
