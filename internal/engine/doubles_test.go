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
	"github.com/smahm006/gear/internal/secrets"
	"github.com/smahm006/gear/internal/templatex"
)

// dispositionModuleStub fails one host. survivorDelay lets cancellation reach its peers
// before they advance.
type dispositionModuleStub struct {
	failHost      string
	disposition   exchange.Disposition
	survivorDelay time.Duration
}

func (m *dispositionModuleStub) NeedsConnection() bool { return true }

func (m *dispositionModuleStub) Evaluate(r *templatex.Resolver, _ *secrets.Registry) (Action, error) {
	vars, _ := r.Value("vars", "{{.}}").(map[string]any)
	return actionStub{
		query: verdictQuery(exchange.NeedsExecution),
		act: func(ctx context.Context, conn connection.Connection, _ string) (*exchange.TaskResponse, error) {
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
		},
	}, r.Err()
}

// countingModuleSpy records how many times each of its methods was called,
// with no other behaviour - used to assert a task list step is never
// reached (e.g. after every host has failed, or after a host has left
// the play).
type countingModuleSpy struct {
	mu    sync.Mutex
	calls int
}

func (m *countingModuleSpy) NeedsConnection() bool { return true }

func (m *countingModuleSpy) Evaluate(_ *templatex.Resolver, _ *secrets.Registry) (Action, error) {
	return actionStub{
		query: func(ctx context.Context, conn connection.Connection) (exchange.QueryResult, error) {
			m.mu.Lock()
			m.calls++
			m.mu.Unlock()
			return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsExecution}), nil
		},
		act: func(ctx context.Context, conn connection.Connection, operation string) (*exchange.TaskResponse, error) {
			resp := exchange.NewTaskResponse()
			resp.Type = map[string]exchange.Response{"Create": exchange.Created, "Modify": exchange.Modified, "Remove": exchange.Removed, "Execute": exchange.Executed}[operation]
			return resp, nil
		},
	}, nil
}

func (m *countingModuleSpy) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

// concurrencyModuleSpy calls enter/leave around a fixed delay in Execute, so
// a test can track how many executions were in flight at once without
// reaching into the engine's own semaphore.
type concurrencyModuleSpy struct {
	enter func()
	leave func()
	delay time.Duration
}

func (m *concurrencyModuleSpy) NeedsConnection() bool { return true }

func (m *concurrencyModuleSpy) Evaluate(_ *templatex.Resolver, _ *secrets.Registry) (Action, error) {
	return actionStub{
		query: verdictQuery(exchange.NeedsExecution),
		act: func(ctx context.Context, conn connection.Connection, _ string) (*exchange.TaskResponse, error) {
			m.enter()
			time.Sleep(m.delay)
			m.leave()
			resp := exchange.NewTaskResponse()
			resp.Type = exchange.Executed
			return resp, nil
		},
	}, nil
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

func (m *failNTimesModuleSpy) NeedsConnection() bool { return true }

func (m *failNTimesModuleSpy) Evaluate(_ *templatex.Resolver, _ *secrets.Registry) (Action, error) {
	return actionStub{
		query: func(ctx context.Context, conn connection.Connection) (exchange.QueryResult, error) {
			m.mu.Lock()
			m.queries++
			failed := m.queries <= m.queryFails
			m.mu.Unlock()
			if failed {
				return exchange.NewQueryFailure(&exchange.TaskResponse{Type: exchange.Failed, Message: "unreadable"}), nil
			}
			return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsExecution}), nil
		},
		act: func(ctx context.Context, conn connection.Connection, _ string) (*exchange.TaskResponse, error) {
			m.mu.Lock()
			m.dispatches++
			n := m.dispatches
			m.mu.Unlock()
			resp := exchange.NewTaskResponse()
			if n <= m.fails {
				resp.Type = exchange.Failed
				resp.Message = "not yet"
				return resp, nil
			}
			resp.Type = exchange.Executed
			return resp, nil
		},
	}, nil
}

func (m *failNTimesModuleSpy) Counts() (queries, dispatches int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.queries, m.dispatches
}

// orderModuleSpy appends its label to a shared, mutex-guarded
// slice on Query, so a test can observe cross-host dispatch timing
// deterministically instead of racing on wall-clock sleeps.
type orderModuleSpy struct {
	label string
	mu    *sync.Mutex
	order *[]string
}

func (m *orderModuleSpy) NeedsConnection() bool { return true }

func (m *orderModuleSpy) Evaluate(_ *templatex.Resolver, _ *secrets.Registry) (Action, error) {
	return actionStub{
		query: func(ctx context.Context, conn connection.Connection) (exchange.QueryResult, error) {
			m.mu.Lock()
			*m.order = append(*m.order, m.label)
			m.mu.Unlock()
			return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsExecution}), nil
		},
		act: func(ctx context.Context, conn connection.Connection, _ string) (*exchange.TaskResponse, error) {
			resp := exchange.NewTaskResponse()
			resp.Type = exchange.Executed
			return resp, nil
		},
	}, nil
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

func (m *verdictModuleSpy) NeedsConnection() bool { return true }

func (m *verdictModuleSpy) Evaluate(_ *templatex.Resolver, _ *secrets.Registry) (Action, error) {
	return m.action(), nil
}

func (m *verdictModuleSpy) action() Action {
	return actionStub{
		query: func(ctx context.Context, conn connection.Connection) (exchange.QueryResult, error) {
			m.record("Query")
			result := exchange.NewQueryVerdict(&exchange.TaskRequest{Type: m.verdict, Changes: m.changes, Observed: m.observed})
			if m.result != nil {
				result = *m.result
			}
			if m.onQuery != nil {
				return result, m.onQuery(ctx)
			}
			return result, nil
		},
		act: func(ctx context.Context, conn connection.Connection, operation string) (*exchange.TaskResponse, error) {
			m.record(operation)
			if m.failWith != nil {
				return nil, m.failWith
			}
			resp := exchange.NewTaskResponse()
			resp.Type = m.respType
			return resp, nil
		},
	}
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

func (m *perHostModuleSpy) NeedsConnection() bool { return true }

func (m *perHostModuleSpy) Evaluate(r *templatex.Resolver, _ *secrets.Registry) (Action, error) {
	vars, _ := r.Value("vars", "{{.}}").(map[string]any)
	host, _ := vars["host"].(string)
	return actionStub{
		query: func(ctx context.Context, conn connection.Connection) (exchange.QueryResult, error) {
			m.record(host, "Query")
			return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: m.verdict}), nil
		},
		act: func(ctx context.Context, conn connection.Connection, _ string) (*exchange.TaskResponse, error) {
			m.record(host, "Create")
			if host == m.failHost {
				return nil, m.failErr
			}
			resp := exchange.NewTaskResponse()
			resp.Type = m.succeeded
			return resp, nil
		},
	}, r.Err()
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

// blockingModuleStub blocks in Query until either its release channel is
// closed or ctx is cancelled, tracking how many calls are currently
// blocked - used to prove context cancellation stops runners rather than
// racing a fixed sleep against scheduling.
type blockingModuleStub struct {
	release chan struct{}
	blocked int64
}

func (m *blockingModuleStub) NeedsConnection() bool { return true }

func (m *blockingModuleStub) Evaluate(_ *templatex.Resolver, _ *secrets.Registry) (Action, error) {
	return actionStub{
		query: func(ctx context.Context, conn connection.Connection) (exchange.QueryResult, error) {
			atomic.AddInt64(&m.blocked, 1)
			defer atomic.AddInt64(&m.blocked, -1)
			select {
			case <-ctx.Done():
				return exchange.QueryResult{}, ctx.Err()
			case <-m.release:
				return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsNothing}), nil
			}
		},
	}, nil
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

// handlerModuleSpy logs every host it ran Execute for, so a test
// can assert a handler ran, how many times, and in what order relative
// to other events.
type handlerModuleSpy struct {
	mu   sync.Mutex
	runs []string
}

func (m *handlerModuleSpy) NeedsConnection() bool { return true }

func (m *handlerModuleSpy) Evaluate(r *templatex.Resolver, _ *secrets.Registry) (Action, error) {
	vars, _ := r.Value("vars", "{{.}}").(map[string]any)
	return actionStub{
		query: verdictQuery(exchange.NeedsExecution),
		act: func(ctx context.Context, conn connection.Connection, _ string) (*exchange.TaskResponse, error) {
			host, _ := vars["host"].(string)
			m.record(host)
			resp := exchange.NewTaskResponse()
			resp.Type = exchange.Executed
			return resp, nil
		},
	}, r.Err()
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

// rendezvousModuleSpy succeeds only once every expected host is running it.
type rendezvousModuleSpy struct {
	handlerModuleSpy
	arrived sync.WaitGroup
}

func (m *rendezvousModuleSpy) Evaluate(r *templatex.Resolver, registry *secrets.Registry) (Action, error) {
	inner, err := m.handlerModuleSpy.Evaluate(r, registry)
	if err != nil {
		return nil, err
	}
	stub := inner.(actionStub)
	run := stub.act
	stub.act = func(ctx context.Context, conn connection.Connection, operation string) (*exchange.TaskResponse, error) {
		m.arrived.Done()
		m.arrived.Wait()
		return run(ctx, conn, operation)
	}
	return stub, nil
}

// hostRoutedModuleStub dispatches to a different Module per host, so two
// hosts in one Task can be told apart without a data race on one fake's
// own call log.
type hostRoutedModuleStub struct {
	byHost map[string]Module
}

func (m *hostRoutedModuleStub) NeedsConnection() bool { return true }

func (m *hostRoutedModuleStub) Evaluate(r *templatex.Resolver, registry *secrets.Registry) (Action, error) {
	host, _ := r.Lookup("vars", "host").(string)
	if err := r.Err(); err != nil {
		return nil, err
	}
	return m.byHost[host].Evaluate(r, registry)
}

// itemModuleSpy logs every item it was called with, per host. It reports Failed
// for items in failItems, and for the first transient[item] calls of an item.
type itemModuleSpy struct {
	mu        sync.Mutex
	calls     []string
	failItems map[string]bool
	transient map[string]int
}

func (m *itemModuleSpy) NeedsConnection() bool { return true }

func (m *itemModuleSpy) Evaluate(r *templatex.Resolver, _ *secrets.Registry) (Action, error) {
	vars, _ := r.Value("vars", "{{.}}").(map[string]any)
	return actionStub{
		query: verdictQuery(exchange.NeedsExecution),
		act: func(ctx context.Context, conn connection.Connection, _ string) (*exchange.TaskResponse, error) {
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
		},
	}, r.Err()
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

// partialChangeModuleSpy creates the resource but reports failure, so a retry must
// query again to see the change.
type partialChangeModuleSpy struct {
	mu      sync.Mutex
	applied bool
	queries int
	creates int
}

func (m *partialChangeModuleSpy) NeedsConnection() bool { return true }

func (m *partialChangeModuleSpy) Evaluate(_ *templatex.Resolver, _ *secrets.Registry) (Action, error) {
	return actionStub{
		query: func(ctx context.Context, conn connection.Connection) (exchange.QueryResult, error) {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.queries++
			if m.applied {
				return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsNothing}), nil
			}
			return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsCreation}), nil
		},
		act: func(ctx context.Context, conn connection.Connection, _ string) (*exchange.TaskResponse, error) {
			m.mu.Lock()
			m.applied = true
			m.creates++
			m.mu.Unlock()
			resp := exchange.NewTaskResponse()
			resp.Type = exchange.Failed
			resp.Message = "partial"
			return resp, nil
		},
	}, nil
}

func (m *partialChangeModuleSpy) Counts() (queries, creates int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.queries, m.creates
}

// actionStub adapts a module double to one attempt. Every mutating and passive
// operation calls act with its own name.
type actionStub struct {
	query func(context.Context, connection.Connection) (exchange.QueryResult, error)
	act   func(context.Context, connection.Connection, string) (*exchange.TaskResponse, error)
}

func (a actionStub) Query(ctx context.Context, conn connection.Connection) (exchange.QueryResult, error) {
	return a.query(ctx, conn)
}

func (a actionStub) Create(ctx context.Context, conn connection.Connection) (*exchange.TaskResponse, error) {
	return a.act(ctx, conn, "Create")
}

func (a actionStub) Modify(ctx context.Context, conn connection.Connection) (*exchange.TaskResponse, error) {
	return a.act(ctx, conn, "Modify")
}

func (a actionStub) Remove(ctx context.Context, conn connection.Connection) (*exchange.TaskResponse, error) {
	return a.act(ctx, conn, "Remove")
}

func (a actionStub) Execute(ctx context.Context, conn connection.Connection) (*exchange.TaskResponse, error) {
	return a.act(ctx, conn, "Execute")
}

func (a actionStub) Passive(ctx context.Context, conn connection.Connection) (*exchange.TaskResponse, error) {
	return a.act(ctx, conn, "Passive")
}

// verdictQuery answers every query with the same verdict.
func verdictQuery(verdict exchange.Request) func(context.Context, connection.Connection) (exchange.QueryResult, error) {
	return func(context.Context, connection.Connection) (exchange.QueryResult, error) {
		return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: verdict}), nil
	}
}

// queryOnlyModuleSpy returns an Action that supports no operation beyond Query,
// and counts its evaluations.
type queryOnlyModuleSpy struct {
	verdict     exchange.Request
	evaluations int
}

func (m *queryOnlyModuleSpy) NeedsConnection() bool { return true }

func (m *queryOnlyModuleSpy) Evaluate(*templatex.Resolver, *secrets.Registry) (Action, error) {
	m.evaluations++
	return &queryOnlyActionStub{verdict: m.verdict}, nil
}

type queryOnlyActionStub struct {
	BaseAction
	verdict exchange.Request
}

func (a *queryOnlyActionStub) Query(ctx context.Context, conn connection.Connection) (exchange.QueryResult, error) {
	return verdictQuery(a.verdict)(ctx, conn)
}

// isolationModuleSpy records, for each operation, which evaluation's Action ran
// it and how often that Action had already been queried.
type isolationModuleSpy struct {
	mu          sync.Mutex
	evaluations int
	seen        []string
}

func (m *isolationModuleSpy) NeedsConnection() bool { return true }

func (m *isolationModuleSpy) Evaluate(*templatex.Resolver, *secrets.Registry) (Action, error) {
	m.mu.Lock()
	m.evaluations++
	id := m.evaluations
	m.mu.Unlock()
	queries := 0
	record := func(operation string) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.seen = append(m.seen, fmt.Sprintf("%d:%s:%d", id, operation, queries))
	}
	return actionStub{
		query: func(ctx context.Context, conn connection.Connection) (exchange.QueryResult, error) {
			queries++
			record("Query")
			return verdictQuery(exchange.NeedsExecution)(ctx, conn)
		},
		act: func(_ context.Context, _ connection.Connection, operation string) (*exchange.TaskResponse, error) {
			record(operation)
			return &exchange.TaskResponse{Type: exchange.Failed}, nil
		},
	}, nil
}

// persistentFailureModuleSpy tracks attempts and peak concurrency while one host
// keeps failing.
type persistentFailureModuleSpy struct {
	mu           sync.Mutex
	failHost     string
	calls        map[string]int
	active, peak int
}

func (m *persistentFailureModuleSpy) NeedsConnection() bool { return true }

func (m *persistentFailureModuleSpy) Evaluate(r *templatex.Resolver, _ *secrets.Registry) (Action, error) {
	host, _ := r.Lookup("vars", "host").(string)
	return actionStub{
		query: verdictQuery(exchange.NeedsExecution),
		act: func(context.Context, connection.Connection, string) (*exchange.TaskResponse, error) {
			m.mu.Lock()
			m.active++
			m.peak = max(m.peak, m.active)
			if m.calls == nil {
				m.calls = make(map[string]int)
			}
			m.calls[host]++
			m.mu.Unlock()

			time.Sleep(10 * time.Millisecond)

			m.mu.Lock()
			m.active--
			m.mu.Unlock()

			resp := exchange.NewTaskResponse()
			if host == m.failHost {
				resp.Type = exchange.Failed
				resp.Message = "persistent"
				return resp, nil
			}
			resp.Type = exchange.Executed
			return resp, nil
		},
	}, r.Err()
}
