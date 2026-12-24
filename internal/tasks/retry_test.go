package tasks

import (
	"context"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/exchange"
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
func TestRetryPolicyResolvesErrorsToDisposition(t *testing.T) {
	cases := []struct {
		name string
		and  *modules.And
		want exchange.Disposition
	}{
		{name: "nil and defaults to drop", and: nil, want: exchange.Drop},
		{name: "omitted errors defaults to drop", and: &modules.And{}, want: exchange.Drop},
		{name: "ignore", and: &modules.And{Errors: modules.ErrorsIgnore}, want: exchange.Ignore},
		{name: "abort", and: &modules.And{Errors: modules.ErrorsAbort}, want: exchange.Abort},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, got := retryPolicy(tc.and)
			if got != tc.want {
				t.Fatalf("onFailure = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRetryPolicyResolvesRetryAndDelay(t *testing.T) {
	retries, delay, _ := retryPolicy(&modules.And{Retry: 5, Delay: 10})
	if retries != 5 {
		t.Fatalf("retries = %d, want 5", retries)
	}
	if delay != 10*time.Second {
		t.Fatalf("delay = %v, want 10s", delay)
	}
}

func TestRetryPolicyNilAndHasNoRetries(t *testing.T) {
	retries, delay, _ := retryPolicy(nil)
	if retries != 0 || delay != 0 {
		t.Fatalf("retries/delay = %d/%v, want 0/0", retries, delay)
	}
}

// alwaysFailModule mirrors the engine package's test double: it fails
// every write call with a fixed error.
type alwaysFailModule struct {
	failErr error
}

func (m *alwaysFailModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	return &exchange.TaskRequest{Type: exchange.Execute}, nil
}
func (m *alwaysFailModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, m.failErr
}
func (m *alwaysFailModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, m.failErr
}
func (m *alwaysFailModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, m.failErr
}
func (m *alwaysFailModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, m.failErr
}
