package tasks

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/tasks/modules"
)

// failNTimesModule fails its Execute call the first n times, then
// succeeds - used to prove retry actually re-attempts the call rather than
// giving up after the first failure.
type failNTimesModule struct {
	mu    sync.Mutex
	fails int
	calls int
}

func (m *failNTimesModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	return &exchange.TaskRequest{Type: exchange.Execute}, nil
}

func (m *failNTimesModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.Execute(ctx, conn, req, vars)
}
func (m *failNTimesModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.Execute(ctx, conn, req, vars)
}
func (m *failNTimesModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.Execute(ctx, conn, req, vars)
}

func (m *failNTimesModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	if m.calls <= m.fails {
		return nil, errors.New("not yet")
	}
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Executed
	return resp, nil
}

func TestRetryModuleRetriesUpToLimitThenSucceeds(t *testing.T) {
	inner := &failNTimesModule{fails: 2}
	m := decorateModule(inner, &modules.And{Retry: 2}, nil)

	resp, err := m.Execute(context.Background(), nil, nil, nil)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Type != exchange.Executed {
		t.Fatalf("resp.Type = %v, want Executed", resp.Type)
	}
	if inner.calls != 3 {
		t.Fatalf("inner.calls = %d, want 3 (1 original + 2 retries)", inner.calls)
	}
}

func TestRetryModuleGivesUpAfterRetriesExhausted(t *testing.T) {
	inner := &failNTimesModule{fails: 10}
	m := decorateModule(inner, &modules.And{Retry: 2}, nil)

	_, err := m.Execute(context.Background(), nil, nil, nil)
	if err == nil {
		t.Fatal("expected an error once retries are exhausted")
	}
	if inner.calls != 3 {
		t.Fatalf("inner.calls = %d, want 3 (1 original + 2 retries)", inner.calls)
	}
}

func TestRetryModuleWaitsDelayBetweenAttempts(t *testing.T) {
	inner := &failNTimesModule{fails: 1}
	m := decorateModule(inner, &modules.And{Retry: 1, Delay: 1}, nil)

	start := time.Now()
	if _, err := m.Execute(context.Background(), nil, nil, nil); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if elapsed := time.Since(start); elapsed < time.Second {
		t.Fatalf("Execute returned after %v, want at least the 1s delay", elapsed)
	}
}

func TestIgnoreErrorsModuleConvertsFailureToSkipped(t *testing.T) {
	inner := &alwaysFailModule{failErr: errors.New("boom")}
	m := decorateModule(inner, &modules.And{IgnoreErrors: true}, nil)

	resp, err := m.Execute(context.Background(), nil, nil, nil)
	if err != nil {
		t.Fatalf("Execute returned an error, ignore_errors should have swallowed it: %v", err)
	}
	if resp.Type != exchange.Skipped {
		t.Fatalf("resp.Type = %v, want Skipped", resp.Type)
	}
	if resp.Message == "" {
		t.Fatal("expected the original failure message to survive in resp.Message")
	}
}

func TestDecorateModuleWithNoModifiersReturnsSameModule(t *testing.T) {
	inner := &failNTimesModule{}
	if decorateModule(inner, nil, nil) != engine.Module(inner) {
		t.Fatal("decorateModule(m, nil, nil) should return m unwrapped")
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
