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

// failingResponseModule fails its write call with a Failed response rather
// than a Go error - the only shape and.errors is allowed to reclassify
// (D13); a Go error from the module call itself is always one of the fatal
// classes (connection, template, validation, internal) and and.errors
// never touches it.
type failingResponseModule struct {
	message string
}

func (m *failingResponseModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	return &exchange.TaskRequest{Type: exchange.Execute}, nil
}
func (m *failingResponseModule) act() (*exchange.TaskResponse, error) {
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Failed
	resp.Message = m.message
	return resp, nil
}
func (m *failingResponseModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act()
}
func (m *failingResponseModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act()
}
func (m *failingResponseModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act()
}
func (m *failingResponseModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act()
}

func TestErrorsIgnoreKeepsFailedResponseVisibleButMarksItIgnored(t *testing.T) {
	inner := &failingResponseModule{message: "boom"}
	m := decorateModule(inner, &modules.And{Errors: modules.ErrorsIgnore}, nil)

	resp, err := m.Execute(context.Background(), nil, nil, nil)
	if err != nil {
		t.Fatalf("Execute returned an error, and.errors: ignore must still report success to the caller: %v", err)
	}
	if resp.Type != exchange.Failed {
		t.Fatalf("resp.Type = %v, want Failed - ignore keeps the failure visible, it does not hide it", resp.Type)
	}
	if resp.Disposition != exchange.Ignore {
		t.Fatalf("resp.Disposition = %v, want Ignore", resp.Disposition)
	}
	if resp.Message != "boom" {
		t.Fatalf("resp.Message = %q, want the original failure message preserved", resp.Message)
	}
}

func TestErrorsAbortMarksTheResponseAbort(t *testing.T) {
	inner := &failingResponseModule{message: "boom"}
	m := decorateModule(inner, &modules.And{Errors: modules.ErrorsAbort}, nil)

	resp, err := m.Execute(context.Background(), nil, nil, nil)
	if err != nil {
		t.Fatalf("Execute returned an error: %v", err)
	}
	if resp.Type != exchange.Failed {
		t.Fatalf("resp.Type = %v, want Failed", resp.Type)
	}
	if resp.Disposition != exchange.Abort {
		t.Fatalf("resp.Disposition = %v, want Abort", resp.Disposition)
	}
}

func TestErrorsIgnoreDoesNotMaskAGoErrorFromTheModule(t *testing.T) {
	inner := &alwaysFailModule{failErr: errors.New("boom")}
	m := decorateModule(inner, &modules.And{Errors: modules.ErrorsIgnore}, nil)

	_, err := m.Execute(context.Background(), nil, nil, nil)
	if err == nil {
		t.Fatal("expected the Go error to stay fatal even under and.errors: ignore (D13)")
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
