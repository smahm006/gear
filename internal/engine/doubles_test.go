package engine

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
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

func (m *dispositionModuleStub) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsExecution}), nil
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

func (m *countingModuleSpy) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	m.mu.Lock()
	m.calls++
	m.mu.Unlock()
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsExecution}), nil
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

func (m *concurrencyModuleSpy) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsExecution}), nil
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

// failNTimesModuleSpy fails its Query the first queryFails times and its
// Execute call the first fails times, then succeeds. It counts Query separately from Execute so a test can prove
// the engine's retry loop re-queries on every attempt rather than reusing
// the first attempt's verdict.
type failNTimesModuleSpy struct {
	mu         sync.Mutex
	fails      int
	queryFails int
	queries    int
	dispatches int
}

func (m *failNTimesModuleSpy) Counts() (queries, dispatches int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.queries, m.dispatches
}

func (m *failNTimesModuleSpy) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	m.mu.Lock()
	m.queries++
	failed := m.queries <= m.queryFails
	m.mu.Unlock()
	if failed {
		return exchange.NewQueryFailure(&exchange.TaskResponse{Type: exchange.Failed, Message: "unreadable"}), nil
	}
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsExecution}), nil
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

func (m *orderModuleSpy) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	m.mu.Lock()
	*m.order = append(*m.order, m.label)
	m.mu.Unlock()
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsExecution}), nil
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

// verdictModuleSpy answers a fixed verdict from Query, logs every method invoked so tests
// can assert exactly which one the engine dispatched to, and can be told
// to fail a write call to exercise failure propagation.
type verdictModuleSpy struct {
	mu       sync.Mutex
	calls    []string
	verdict  exchange.Request
	changes  []string
	observed map[string]interface{}
	respType exchange.Response
	failWith error
	onQuery  func(ctx context.Context) error
	// result, when set, replaces the verdict.
	result *exchange.QueryResult
}

func (m *verdictModuleSpy) record(method string) {
	m.mu.Lock()
	m.calls = append(m.calls, method)
	m.mu.Unlock()
}

func (m *verdictModuleSpy) Calls() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.calls))
	copy(out, m.calls)
	return out
}

func (m *verdictModuleSpy) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	m.record("Query")
	result := exchange.NewQueryVerdict(&exchange.TaskRequest{Type: m.verdict, Changes: m.changes, Observed: m.observed})
	if m.result != nil {
		result = *m.result
	}
	if m.onQuery != nil {
		return result, m.onQuery(ctx)
	}
	return result, nil
}

func (m *verdictModuleSpy) act(method string) (*exchange.TaskResponse, error) {
	m.record(method)
	if m.failWith != nil {
		return nil, m.failWith
	}
	resp := exchange.NewTaskResponse()
	resp.Type = m.respType
	return resp, nil
}

func (m *verdictModuleSpy) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act("Create")
}

func (m *verdictModuleSpy) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act("Modify")
}

func (m *verdictModuleSpy) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act("Remove")
}

func (m *verdictModuleSpy) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act("Execute")
}

// passiveModuleSpy is a verdictModuleSpy that also opts into PassiveModule, so a
// test can prove the engine dispatches it in full under --check instead of
// short-circuiting the way an ordinary connection-requiring module would.
type passiveModuleSpy struct {
	verdictModuleSpy
}

func (m *passiveModuleSpy) Passive() bool { return true }

// perHostModuleSpy fails its write call for exactly one named host, so tests
// can assert that only the failing host leaves the play.
type perHostModuleSpy struct {
	mu        sync.Mutex
	calls     []string
	verdict   exchange.Request
	failHost  string
	failErr   error
	succeeded exchange.Response
}

func (m *perHostModuleSpy) record(host, method string) {
	m.mu.Lock()
	m.calls = append(m.calls, host+":"+method)
	m.mu.Unlock()
}

func (m *perHostModuleSpy) Calls() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.calls))
	copy(out, m.calls)
	return out
}

func (m *perHostModuleSpy) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	host, _ := vars["host"].(string)
	m.record(host, "Query")
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: m.verdict}), nil
}

func (m *perHostModuleSpy) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	host, _ := vars["host"].(string)
	m.record(host, "Create")
	if host == m.failHost {
		return nil, m.failErr
	}
	resp := exchange.NewTaskResponse()
	resp.Type = m.succeeded
	return resp, nil
}

func (m *perHostModuleSpy) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.Create(ctx, conn, req, vars)
}

func (m *perHostModuleSpy) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.Create(ctx, conn, req, vars)
}

func (m *perHostModuleSpy) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.Create(ctx, conn, req, vars)
}

// blockingModuleStub blocks in Query until either its release channel is
// closed or ctx is cancelled, tracking how many calls are currently
// blocked - used to prove context cancellation stops runners rather than
// racing a fixed sleep against scheduling.
type blockingModuleStub struct {
	release chan struct{}
	blocked int64
}

func (m *blockingModuleStub) waitUntilAllBlocked(t *testing.T, n int) {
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

func (m *blockingModuleStub) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	atomic.AddInt64(&m.blocked, 1)
	defer atomic.AddInt64(&m.blocked, -1)
	select {
	case <-ctx.Done():
		return exchange.QueryResult{}, ctx.Err()
	case <-m.release:
		return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsNothing}), nil
	}
}

func (m *blockingModuleStub) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}

func (m *blockingModuleStub) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}

func (m *blockingModuleStub) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}

func (m *blockingModuleStub) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}

// handlerModuleSpy logs every host it ran Execute for, so a test
// can assert a handler ran, how many times, and in what order relative
// to other events.
type handlerModuleSpy struct {
	mu   sync.Mutex
	runs []string
}

func (m *handlerModuleSpy) record(host string) {
	m.mu.Lock()
	m.runs = append(m.runs, host)
	m.mu.Unlock()
}

func (m *handlerModuleSpy) Runs() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.runs)
}

func (m *handlerModuleSpy) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsExecution}), nil
}
func (m *handlerModuleSpy) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *handlerModuleSpy) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *handlerModuleSpy) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *handlerModuleSpy) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	host, _ := vars["host"].(string)
	m.record(host)
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Executed
	return resp, nil
}

// rendezvousModuleSpy succeeds only once every expected host is running it.
type rendezvousModuleSpy struct {
	handlerModuleSpy
	arrived sync.WaitGroup
}

func (m *rendezvousModuleSpy) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	m.arrived.Done()
	m.arrived.Wait()
	return m.handlerModuleSpy.Execute(ctx, conn, req, vars)
}

// hostRoutedModuleStub dispatches to a different Module per host, so two
// hosts in one Task can be told apart without a data race on one fake's
// own call log.
type hostRoutedModuleStub struct {
	byHost map[string]Module
}

func (m *hostRoutedModuleStub) pick(vars map[string]interface{}) Module {
	host, _ := vars["host"].(string)
	return m.byHost[host]
}
func (m *hostRoutedModuleStub) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	return m.pick(vars).Query(ctx, conn, vars)
}
func (m *hostRoutedModuleStub) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.pick(vars).Create(ctx, conn, req, vars)
}
func (m *hostRoutedModuleStub) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.pick(vars).Modify(ctx, conn, req, vars)
}
func (m *hostRoutedModuleStub) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.pick(vars).Remove(ctx, conn, req, vars)
}
func (m *hostRoutedModuleStub) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.pick(vars).Execute(ctx, conn, req, vars)
}

// itemModuleSpy logs every item it was called with, per host. It reports Failed
// for items in failItems, and for the first transient[item] calls of an item.
type itemModuleSpy struct {
	mu        sync.Mutex
	calls     []string
	failItems map[string]bool
	transient map[string]int
}

func (m *itemModuleSpy) record(vars map[string]interface{}) {
	m.mu.Lock()
	defer m.mu.Unlock()
	host, _ := vars["host"].(string)
	item := fmt.Sprintf("%v", vars["item"])
	m.calls = append(m.calls, host+":"+item)
}

func (m *itemModuleSpy) Calls() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.calls)
}

func (m *itemModuleSpy) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsExecution}), nil
}

func (m *itemModuleSpy) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	m.record(vars)
	resp := exchange.NewTaskResponse()
	item := fmt.Sprintf("%v", vars["item"])
	m.mu.Lock()
	transient := m.transient[item] > 0
	if transient {
		m.transient[item]--
	}
	m.mu.Unlock()
	if m.failItems[item] || transient {
		resp.Type = exchange.Failed
		resp.Message = "boom: " + item
		return resp, nil
	}
	resp.Type = exchange.Executed
	return resp, nil
}

func (m *itemModuleSpy) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.Execute(ctx, conn, req, vars)
}
func (m *itemModuleSpy) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.Execute(ctx, conn, req, vars)
}
func (m *itemModuleSpy) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.Execute(ctx, conn, req, vars)
}

// partialChangeModuleSpy creates the resource but reports failure, so a retry must
// query again to see the change.
type partialChangeModuleSpy struct {
	mu      sync.Mutex
	applied bool
	queries int
	creates int
}

func (m *partialChangeModuleSpy) Counts() (queries, creates int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.queries, m.creates
}

func (m *partialChangeModuleSpy) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.queries++
	if m.applied {
		return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsNothing}), nil
	}
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsCreation}), nil
}

func (m *partialChangeModuleSpy) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	m.mu.Lock()
	m.applied = true
	m.creates++
	m.mu.Unlock()
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Failed
	resp.Message = "partial"
	return resp, nil
}
func (m *partialChangeModuleSpy) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *partialChangeModuleSpy) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *partialChangeModuleSpy) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
