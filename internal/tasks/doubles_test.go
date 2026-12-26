package tasks

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/exchange"
)

// eventSinkSpy records every event published to it, safe for the
// concurrent delivery the bus itself already serializes through Run - a
// mutex guards only the slice a test reads back afterward.
type eventSinkSpy struct {
	mu   sync.Mutex
	logs []events.Event
}

func (s *eventSinkSpy) Handle(env events.Envelope) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logs = append(s.logs, env.Event)
}

func (s *eventSinkSpy) events() []events.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]events.Event, len(s.logs))
	copy(out, s.logs)
	return out
}

// failingModuleStub fails every write call with a fixed error, standing in
// for a command that cannot succeed.
type failingModuleStub struct {
	failErr error
}

func (m *failingModuleStub) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsExecution}), nil
}
func (m *failingModuleStub) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, m.failErr
}
func (m *failingModuleStub) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, m.failErr
}
func (m *failingModuleStub) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, m.failErr
}
func (m *failingModuleStub) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, m.failErr
}

// flakyModuleStub fails its first fails Execute calls, then succeeds. A real
// module cannot fail a chosen number of times without external state.
type flakyModuleStub struct {
	fails int
	calls int
}

func (m *flakyModuleStub) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsExecution}), nil
}
func (m *flakyModuleStub) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.Execute(ctx, conn, req, vars)
}
func (m *flakyModuleStub) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.Execute(ctx, conn, req, vars)
}
func (m *flakyModuleStub) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.Execute(ctx, conn, req, vars)
}
func (m *flakyModuleStub) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	m.calls++
	resp := exchange.NewTaskResponse()
	if m.calls <= m.fails {
		resp.Type = exchange.Failed
		resp.Message = "not yet"
		return resp, nil
	}
	resp.Type = exchange.Executed
	return resp, nil
}

// matchedModuleStub always reports IsMatched - a no-op task, used where the
// test only cares about the banner or the host fan-out, not the verdict.
type matchedModuleStub struct{}

func (matchedModuleStub) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsNothing}), nil
}
func (matchedModuleStub) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (matchedModuleStub) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (matchedModuleStub) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (matchedModuleStub) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}

// recordingModuleSpy captures the vars it was queried with, so a test can
// assert what Task.Run actually handed the module - gear_sudo, item, and so
// on - without a real connection.
type recordingModuleSpy struct {
	mu      sync.Mutex
	queried []map[string]interface{}
}

func (m *recordingModuleSpy) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	m.mu.Lock()
	m.queried = append(m.queried, vars)
	m.mu.Unlock()
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsNothing}), nil
}
func (m *recordingModuleSpy) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *recordingModuleSpy) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *recordingModuleSpy) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *recordingModuleSpy) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}

// previewModuleStub predicts changes without touching the filesystem.
type previewModuleStub struct {
	verdict exchange.Request
}

func (m *previewModuleStub) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: m.verdict, Changes: []string{"mode"}}), nil
}
func (m *previewModuleStub) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("mutating dispatch under --check")
}
func (m *previewModuleStub) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("mutating dispatch under --check")
}
func (m *previewModuleStub) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("mutating dispatch under --check")
}
func (m *previewModuleStub) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("mutating dispatch under --check")
}

// concurrencyModuleSpy measures peak concurrent executions. Run it inside
// synctest, where its delay ends only once every other host is blocked.
type concurrencyModuleSpy struct {
	matchedModuleStub
	mu        sync.Mutex
	inside    int
	maxInside int
}

func (m *concurrencyModuleSpy) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsExecution}), nil
}
func (m *concurrencyModuleSpy) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	m.mu.Lock()
	m.inside++
	m.maxInside = max(m.maxInside, m.inside)
	m.mu.Unlock()
	time.Sleep(time.Second)
	m.mu.Lock()
	m.inside--
	m.mu.Unlock()
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Executed
	return resp, nil
}

// installSudoSpy puts a sudo on PATH that prints its arguments, one per line,
// without running the command.
func installSudoSpy(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sudo"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
}

// passiveModule is a connection-free fake: it reports a fixed verdict and
// response and records every connection it was handed, so a test can
// prove tasks.Task never dials a target for it.
type passiveModule struct {
	verdict exchange.Request
	resp    exchange.Response
	conns   []connection.Connection
}

func (m *passiveModule) Passive() bool { return true }

func (m *passiveModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	m.conns = append(m.conns, conn)
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: m.verdict}), nil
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

// queryStub returns a fixed verdict with an observed original state, or the
// failure when one is set.
type queryStub struct {
	engine.Module
	verdict exchange.Request
	failure *exchange.TaskResponse
}

func (m queryStub) Query(context.Context, connection.Connection, map[string]any) (exchange.QueryResult, error) {
	if m.failure != nil {
		return exchange.NewQueryFailure(m.failure), nil
	}
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: m.verdict, Observed: map[string]any{"state": "original"}}), nil
}

// A slow host waits for a different host to enter the following task.
type barrierModule struct {
	matchedModuleStub
	query func(context.Context, map[string]any) error
}

func (m barrierModule) Query(ctx context.Context, _ connection.Connection, vars map[string]any) (exchange.QueryResult, error) {
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsNothing}), m.query(ctx, vars)
}
