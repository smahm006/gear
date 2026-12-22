// retry_test.go exercises D14's retry lifecycle end to end through
// Tasks.Run - saves and FailedHosts bookkeeping - rather than just the
// engine package's own unit tests of Task.run in isolation.

package tasks

import (
	"context"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/tasks/modules"
)

// eventuallySucceedsModule fails its Execute call the first n times, then
// succeeds - used to prove and.retry is wired from the task's own And
// field all the way through to the engine's attempt loop.
type eventuallySucceedsModule struct {
	fails int
	calls int
}

func (m *eventuallySucceedsModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	return &exchange.TaskRequest{Type: exchange.Execute}, nil
}
func (m *eventuallySucceedsModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.Execute(ctx, conn, req, vars)
}
func (m *eventuallySucceedsModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.Execute(ctx, conn, req, vars)
}
func (m *eventuallySucceedsModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.Execute(ctx, conn, req, vars)
}
func (m *eventuallySucceedsModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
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

func TestAndRetrySucceedsAfterFailuresAndSavesAttempts(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "solo")

	task := &Task{
		Name:   "t",
		Module: &eventuallySucceedsModule{fails: 1},
		And:    &modules.And{Retry: 5},
		Save:   "result",
	}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}
	rs.Stop()

	if _, ok := rs.Status.FailedHosts["solo"]; ok {
		t.Fatal("solo should not be dropped - the task eventually succeeded")
	}
	result, ok := rs.Status.HostVariables["solo"]["result"].(map[string]interface{})
	if !ok {
		t.Fatalf("saved result = %#v, want a map", rs.Status.HostVariables["solo"]["result"])
	}
	if result["failed"] != false {
		t.Fatalf("result[failed] = %v, want false", result["failed"])
	}
	if result["attempts"] != 2 {
		t.Fatalf("result[attempts] = %v, want 2 (1 failure then success)", result["attempts"])
	}
}

func TestAndRetryExhaustionDropsHostLikeAnyOtherFailure(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "solo")

	task := &Task{
		Name:   "t",
		Module: &eventuallySucceedsModule{fails: 99},
		And:    &modules.And{Retry: 1},
		Save:   "result",
	}
	if err := task.Run(t.Context(), rs); err == nil {
		t.Fatal("Task.Run: want *NoLiveHostsError once the only host exhausts its retries")
	}
	rs.Stop()

	if _, ok := rs.Status.FailedHosts["solo"]; !ok {
		t.Fatal("solo should be dropped once and.retry is exhausted under the default fail policy")
	}
}

func TestAndRetryWithoutConfigurationNeverSetsAttempts(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "solo")

	task := &Task{Name: "t", Module: &eventuallySucceedsModule{}, Save: "result"}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}
	rs.Stop()

	result := rs.Status.HostVariables["solo"]["result"].(map[string]interface{})
	if _, ok := result["attempts"]; ok {
		t.Fatalf("result[attempts] = %v, want absent - and.retry was never configured", result["attempts"])
	}
}
