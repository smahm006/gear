package engine_test

import (
	"context"
	"fmt"
	"maps"
	"runtime"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/tasks/modules"
)

func TestFiftyHosts(t *testing.T) {
	flags, err := cli.Parse([]string{"--forks", "4"})
	if err != nil {
		t.Fatal(err)
	}
	shell, err := modules.NewShell("true")
	if err != nil {
		t.Fatal(err)
	}
	for _, strategy := range []engine.Strategy{engine.TaskOrder, engine.HostOrder} {
		t.Run(strategy.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				hosts := make([]*engine.Host, 50)
				for i := range hosts {
					hosts[i] = &engine.Host{Name: fmt.Sprintf("host-%02d", i)}
				}
				// Virtual time advances only when every worker is blocked.
				// Count overlapping dials, excluding idle warm connections.
				var mu sync.Mutex
				active, peak := 0, 0
				dial := func(_ context.Context, h *engine.Host) (bool, error) {
					mu.Lock()
					active++
					peak = max(active, peak)
					mu.Unlock()
					time.Sleep(time.Second)
					h.Conn = connection.NewAbsent()
					mu.Lock()
					active--
					mu.Unlock()
					return true, nil
				}
				opts := engine.Options{Strategy: strategy, Forks: flags.Forks}
				tasks := []engine.Task{{Name: "probe", Module: shell, Prepare: dial}}
				seen := make(map[string]int)
				var before, after runtime.MemStats
				runtime.ReadMemStats(&before)
				failed := engine.Run(t.Context(), hosts, tasks, opts, func(out engine.TaskOutcome) {
					mu.Lock()
					defer mu.Unlock()
					seen[out.Host]++
				})
				runtime.ReadMemStats(&after)
				if len(failed) != 0 || peak != 4 {
					t.Fatalf("peak dials = %d, failures = %v, want 4 and none", peak, failed)
				}
				for _, h := range hosts {
					if seen[h.Name] != 1 {
						t.Errorf("%s ran %d times, want 1", h.Name, seen[h.Name])
					}
				}
				// Total allocations bound even short-lived heap use. Allow 64 KiB
				// per null task plus 1 MiB for runtime and race-build overhead.
				budget := uint64(len(hosts)*(64<<10) + (1 << 20))
				if used := after.TotalAlloc - before.TotalAlloc; used > budget {
					t.Errorf("allocated %d bytes, budget %d", used, budget)
				}
			})
		})
	}
}

// persistentFailureModuleSpy tracks attempts and peak concurrency while one host keeps
// failing.
type persistentFailureModuleSpy struct {
	mu           sync.Mutex
	failHost     string
	calls        map[string]int
	active, peak int
}

func (m *persistentFailureModuleSpy) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsExecution}), nil
}

func (m *persistentFailureModuleSpy) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	host, _ := vars["host"].(string)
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
}

func (m *persistentFailureModuleSpy) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *persistentFailureModuleSpy) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *persistentFailureModuleSpy) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}

func TestFiftyHostsWithRetries(t *testing.T) {
	const forks = 20
	const hostCount = 50
	const failHost = "host-00"

	cases := []struct {
		name          string
		onFailure     exchange.Disposition
		wantFailed    []string
		wantSecond    int // second task runs on the failing host
		wantSurvivors int
	}{
		{name: "fail", onFailure: exchange.Drop, wantFailed: []string{failHost}, wantSurvivors: hostCount - 1},
		{name: "ignore", onFailure: exchange.Ignore, wantSecond: 1, wantSurvivors: hostCount},
	}

	runOnce := func(t *testing.T, strategy engine.Strategy, onFailure exchange.Disposition) (map[string]error, *scaleCountingModuleSpy) {
		t.Helper()
		hosts := make([]*engine.Host, hostCount)
		for i := range hosts {
			name := fmt.Sprintf("host-%02d", i)
			hosts[i] = &engine.Host{Name: name, Conn: connection.NewAbsent(), Vars: map[string]any{"host": name}}
		}
		m := &persistentFailureModuleSpy{failHost: failHost}
		second := &scaleCountingModuleSpy{}
		tasks := []engine.Task{
			{Name: "first", Module: m, Retries: 5, Delay: time.Second, OnFailure: onFailure},
			{Name: "second", Module: second},
		}

		failed := engine.Run(t.Context(), hosts, tasks, engine.Options{Forks: forks, Strategy: strategy}, func(engine.TaskOutcome) {})

		if m.peak != forks {
			t.Fatalf("peak concurrent calls = %d, want exactly %d", m.peak, forks)
		}
		if got := m.calls[failHost]; got != 6 {
			t.Fatalf("%s attempts = %d, want 6 (1 original + 5 retries)", failHost, got)
		}
		for _, h := range hosts {
			if h.Name == failHost {
				continue
			}
			if got := m.calls[h.Name]; got != 1 {
				t.Errorf("%s attempts = %d, want 1", h.Name, got)
			}
		}
		return failed, second
	}

	for _, strategy := range []engine.Strategy{engine.TaskOrder, engine.HostOrder} {
		for _, tc := range cases {
			t.Run(strategy.String()+"/"+tc.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					failed, second := runOnce(t, strategy, tc.onFailure)

					if got := slices.Sorted(maps.Keys(failed)); !slices.Equal(got, tc.wantFailed) {
						t.Fatalf("failed hosts = %v, want %v (failed = %v)", got, tc.wantFailed, failed)
					}
					if got := second.Count(); got != tc.wantSurvivors {
						t.Fatalf("second task ran %d times, want %d (only survivors)", got, tc.wantSurvivors)
					}
					if got := second.calls[failHost]; got != tc.wantSecond {
						t.Errorf("second task ran %d times on %s, want %d", got, failHost, tc.wantSecond)
					}
				})
			})
		}
	}

	t.Run("task/abort", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			failed, second := runOnce(t, engine.TaskOrder, exchange.Abort)

			if len(failed) != hostCount {
				t.Fatalf("failed = %d hosts, want all %d dropped by the abort", len(failed), hostCount)
			}
			if got := second.Count(); got != 0 {
				t.Fatalf("second task ran %d times, want 0 - task order's barrier must prevent it everywhere", got)
			}
		})
	})

	t.Run("host/abort", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			failed, _ := runOnce(t, engine.HostOrder, exchange.Abort)

			if _, ok := failed[failHost]; !ok {
				t.Fatalf("failed = %v, want %q present - abort still drops the host that exhausted its retries", failed, failHost)
			}
		})
	})
}

// scaleCountingModuleSpy counts second-task executions on each host.
type scaleCountingModuleSpy struct {
	mu    sync.Mutex
	calls map[string]int
}

func (m *scaleCountingModuleSpy) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	total := 0
	for _, n := range m.calls {
		total += n
	}
	return total
}

func (m *scaleCountingModuleSpy) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsExecution}), nil
}

func (m *scaleCountingModuleSpy) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	host, _ := vars["host"].(string)
	m.mu.Lock()
	if m.calls == nil {
		m.calls = make(map[string]int)
	}
	m.calls[host]++
	m.mu.Unlock()
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Executed
	return resp, nil
}

func (m *scaleCountingModuleSpy) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *scaleCountingModuleSpy) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *scaleCountingModuleSpy) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
