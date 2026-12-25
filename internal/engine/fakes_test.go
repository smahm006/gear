package engine

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/exchange"
)

// fakeModule is a configurable Module for engine tests: it
// answers a fixed verdict from Query, logs every method invoked so tests
// can assert exactly which one the engine dispatched to, and can be told
// to fail a write call to exercise failure propagation.
type fakeModule struct {
	mu       sync.Mutex
	calls    []string
	verdict  exchange.Request
	changes  []string
	observed map[string]interface{}
	respType exchange.Response
	failWith error
	onQuery  func(ctx context.Context) error
}

func (m *fakeModule) record(method string) {
	m.mu.Lock()
	m.calls = append(m.calls, method)
	m.mu.Unlock()
}

func (m *fakeModule) Calls() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.calls))
	copy(out, m.calls)
	return out
}

func (m *fakeModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	m.record("Query")
	if m.onQuery != nil {
		if err := m.onQuery(ctx); err != nil {
			return nil, err
		}
	}
	return &exchange.TaskRequest{Type: m.verdict, Changes: m.changes, Observed: m.observed}, nil
}

func (m *fakeModule) act(method string) (*exchange.TaskResponse, error) {
	m.record(method)
	if m.failWith != nil {
		return nil, m.failWith
	}
	resp := exchange.NewTaskResponse()
	resp.Type = m.respType
	return resp, nil
}

func (m *fakeModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act("Create")
}

func (m *fakeModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act("Modify")
}

func (m *fakeModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act("Remove")
}

func (m *fakeModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act("Execute")
}

// passiveFakeModule is a fakeModule that also opts into PassiveModule, so a
// test can prove the engine dispatches it in full under --check instead of
// short-circuiting the way an ordinary connection-requiring module would.
type passiveFakeModule struct {
	fakeModule
}

func (m *passiveFakeModule) Passive() bool { return true }

// perHostModule fails its write call for exactly one named host, so tests
// can assert that only the failing host leaves the play.
type perHostModule struct {
	mu        sync.Mutex
	calls     []string
	verdict   exchange.Request
	failHost  string
	failErr   error
	succeeded exchange.Response
}

func (m *perHostModule) record(host, method string) {
	m.mu.Lock()
	m.calls = append(m.calls, host+":"+method)
	m.mu.Unlock()
}

func (m *perHostModule) Calls() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.calls))
	copy(out, m.calls)
	return out
}

func (m *perHostModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	host, _ := vars["host"].(string)
	m.record(host, "Query")
	return &exchange.TaskRequest{Type: m.verdict}, nil
}

func (m *perHostModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	host, _ := vars["host"].(string)
	m.record(host, "Create")
	if host == m.failHost {
		return nil, m.failErr
	}
	resp := exchange.NewTaskResponse()
	resp.Type = m.succeeded
	return resp, nil
}

func (m *perHostModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.Create(ctx, conn, req, vars)
}

func (m *perHostModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.Create(ctx, conn, req, vars)
}

func (m *perHostModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.Create(ctx, conn, req, vars)
}

// alwaysFailModule fails its write call for every host - used to assert
// that a play aborts once no host remains live.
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

// blockingModule blocks in Query until either its release channel is
// closed or ctx is cancelled, tracking how many calls are currently
// blocked - used to prove context cancellation stops runners rather than
// racing a fixed sleep against scheduling.
type blockingModule struct {
	release chan struct{}
	blocked int64
}

func (m *blockingModule) waitUntilAllBlocked(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if atomic.LoadInt64(&m.blocked) >= int64(n) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d calls to block in Query", n)
}

func (m *blockingModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	atomic.AddInt64(&m.blocked, 1)
	defer atomic.AddInt64(&m.blocked, -1)
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-m.release:
		return &exchange.TaskRequest{Type: exchange.Execute}, nil
	}
}

func (m *blockingModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}

func (m *blockingModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}

func (m *blockingModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}

func (m *blockingModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}

// partialChangeModule creates the resource but reports failure, so a retry must
// query again to see the change.
type partialChangeModule struct {
	mu      sync.Mutex
	applied bool
	queries int
	creates int
}

func (m *partialChangeModule) Counts() (queries, creates int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.queries, m.creates
}

func (m *partialChangeModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.queries++
	if m.applied {
		return &exchange.TaskRequest{Type: exchange.IsMatched}, nil
	}
	return &exchange.TaskRequest{Type: exchange.NeedsCreation}, nil
}

func (m *partialChangeModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	m.mu.Lock()
	m.applied = true
	m.creates++
	m.mu.Unlock()
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Failed
	resp.Message = "partial"
	return resp, nil
}
func (m *partialChangeModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *partialChangeModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *partialChangeModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
