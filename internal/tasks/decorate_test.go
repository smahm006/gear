package tasks

import (
	"context"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/tasks/modules"
)

func TestDecorateModuleWithNoReportReturnsSameModule(t *testing.T) {
	inner := &alwaysFailModule{}
	if decorateModule(inner, nil) != engine.Module(inner) {
		t.Fatal("decorateModule(m, nil) should return m unwrapped")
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
