package engine

import (
	"context"
	"sync"
	"time"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/exchange"
)

// dispositionModuleStub fails one host. survivorDelay lets cancellation reach its peers
// before they advance.
type dispositionModuleStub struct {
	failHost      string
	disposition   exchange.Disposition
	survivorDelay time.Duration
}

func (m *dispositionModuleStub) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	return &exchange.TaskRequest{Type: exchange.Execute}, nil
}

func (m *dispositionModuleStub) act(vars map[string]interface{}) (*exchange.TaskResponse, error) {
	host, _ := vars["host"].(string)
	resp := exchange.NewTaskResponse()
	if host == m.failHost {
		resp.Type = exchange.Failed
		resp.Disposition = m.disposition
		resp.Message = "boom"
		return resp, nil
	}
	if m.survivorDelay > 0 {
		time.Sleep(m.survivorDelay)
	}
	resp.Type = exchange.Executed
	return resp, nil
}

func (m *dispositionModuleStub) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act(vars)
}
func (m *dispositionModuleStub) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act(vars)
}
func (m *dispositionModuleStub) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act(vars)
}
func (m *dispositionModuleStub) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act(vars)
}

// countingModuleSpy records how many times each of its methods was called,
// with no other behaviour - used to assert a task list step is never
// reached (e.g. after every host has failed, or after a host has left
// the play).
type countingModuleSpy struct {
	mu    sync.Mutex
	calls int
}

func (m *countingModuleSpy) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

func (m *countingModuleSpy) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	m.mu.Lock()
	m.calls++
	m.mu.Unlock()
	return &exchange.TaskRequest{Type: exchange.Execute}, nil
}

func (m *countingModuleSpy) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Created
	return resp, nil
}

func (m *countingModuleSpy) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Modified
	return resp, nil
}

func (m *countingModuleSpy) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Removed
	return resp, nil
}

func (m *countingModuleSpy) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Executed
	return resp, nil
}

// concurrencyModuleSpy calls enter/leave around a fixed delay in Execute, so
// a test can track how many executions were in flight at once without
// reaching into the engine's own semaphore.
type concurrencyModuleSpy struct {
	enter func()
	leave func()
	delay time.Duration
}

func (m *concurrencyModuleSpy) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	return &exchange.TaskRequest{Type: exchange.Execute}, nil
}

func (m *concurrencyModuleSpy) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}

func (m *concurrencyModuleSpy) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}

func (m *concurrencyModuleSpy) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}

func (m *concurrencyModuleSpy) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	m.enter()
	time.Sleep(m.delay)
	m.leave()
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Executed
	return resp, nil
}

// failNTimesModuleSpy fails its Execute call the first n times, then
// succeeds - it counts Query separately from Execute so a test can prove
// the engine's retry loop re-queries on every attempt rather than reusing
// the first attempt's verdict.
type failNTimesModuleSpy struct {
	mu         sync.Mutex
	fails      int
	queries    int
	dispatches int
}

func (m *failNTimesModuleSpy) Counts() (queries, dispatches int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.queries, m.dispatches
}

func (m *failNTimesModuleSpy) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	m.mu.Lock()
	m.queries++
	m.mu.Unlock()
	return &exchange.TaskRequest{Type: exchange.Execute}, nil
}

func (m *failNTimesModuleSpy) act() *exchange.TaskResponse {
	m.mu.Lock()
	m.dispatches++
	n := m.dispatches
	m.mu.Unlock()
	resp := exchange.NewTaskResponse()
	if n <= m.fails {
		resp.Type = exchange.Failed
		resp.Message = "not yet"
		return resp
	}
	resp.Type = exchange.Executed
	return resp
}

func (m *failNTimesModuleSpy) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act(), nil
}
func (m *failNTimesModuleSpy) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act(), nil
}
func (m *failNTimesModuleSpy) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act(), nil
}
func (m *failNTimesModuleSpy) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act(), nil
}

// orderModuleSpy appends its label to a shared, mutex-guarded
// slice on Query, so a test can observe cross-host dispatch timing
// deterministically instead of racing on wall-clock sleeps.
type orderModuleSpy struct {
	label string
	mu    *sync.Mutex
	order *[]string
}

func (m *orderModuleSpy) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	m.mu.Lock()
	*m.order = append(*m.order, m.label)
	m.mu.Unlock()
	return &exchange.TaskRequest{Type: exchange.Execute}, nil
}

func (m *orderModuleSpy) act() (*exchange.TaskResponse, error) {
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Executed
	return resp, nil
}

func (m *orderModuleSpy) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act()
}
func (m *orderModuleSpy) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act()
}
func (m *orderModuleSpy) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act()
}
func (m *orderModuleSpy) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act()
}
