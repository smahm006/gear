package engine_test

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/tasks/exchange"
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

// persistentFailureModule fails one named host on every attempt and
// succeeds immediately for every other host, tracking per-host call
// counts and peak concurrent calls so a test can measure D35's "50
// hosts, 20 forks, one persistent failure" example directly.
type persistentFailureModule struct {
	mu           sync.Mutex
	failHost     string
	calls        map[string]int
	active, peak int
}

func (m *persistentFailureModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	return &exchange.TaskRequest{Type: exchange.Execute}, nil
}

func (m *persistentFailureModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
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

func (m *persistentFailureModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *persistentFailureModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *persistentFailureModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}

func newRetryScaleHosts(n int) ([]*engine.Host, string) {
	hosts := make([]*engine.Host, n)
	for i := range hosts {
		name := fmt.Sprintf("host-%02d", i)
		hosts[i] = &engine.Host{Name: name, Conn: connection.NewAbsent(), Vars: map[string]interface{}{"host": name}}
	}
	return hosts, hosts[0].Name
}

// TestFiftyHostsWithRetries repeats D35's own example: 50 hosts, 20
// forks, five retries and one persistent failure. The other 49 run
// exactly once each; the failing host takes all six attempts; peak
// concurrency never exceeds the forks cap; and.errors decides how many
// hosts survive into a later task.
func TestFiftyHostsWithRetries(t *testing.T) {
	const forks = 20
	const hostCount = 50

	// and.errors: fail and ignore settle how many hosts survive before
	// Run returns, independent of scheduling order, so both strategies
	// get the same strict assertions. Abort is different: its disposition
	// only stamps once the persistent host exhausts all six attempts,
	// which (unlike the non-retried abort case runner_test.go covers)
	// takes long enough that host order's 49 unblocked peers are certain
	// to have already raced into "second" first - exactly the "no
	// ordering promise" D35 documents for that strategy. So abort is
	// asserted strictly only under task order's hard barrier; host order
	// gets its own lighter check below.
	cases := []struct {
		name          string
		onFailure     exchange.Disposition
		wantSurvivors int
	}{
		{name: "fail", onFailure: exchange.Drop, wantSurvivors: hostCount - 1},
		{name: "ignore", onFailure: exchange.Ignore, wantSurvivors: hostCount},
	}

	runOnce := func(t *testing.T, strategy engine.Strategy, onFailure exchange.Disposition) (failed map[string]error, second *scaleCountingModule, m *persistentFailureModule, failHost string, hosts []*engine.Host) {
		t.Helper()
		hosts, failHost = newRetryScaleHosts(hostCount)
		m = &persistentFailureModule{failHost: failHost}
		second = &scaleCountingModule{}
		tasks := []engine.Task{
			{Name: "first", Module: m, Retries: 5, Delay: time.Second, OnFailure: onFailure},
			{Name: "second", Module: second},
		}
		failed = engine.Run(t.Context(), hosts, tasks, engine.Options{Forks: forks, Strategy: strategy}, func(engine.TaskOutcome) {})
		return failed, second, m, failHost, hosts
	}

	assertAttempts := func(t *testing.T, m *persistentFailureModule, failHost string, hosts []*engine.Host) {
		t.Helper()
		if m.peak > forks {
			t.Fatalf("peak concurrent calls = %d, want <= %d", m.peak, forks)
		}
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
	}

	for _, strategy := range []engine.Strategy{engine.TaskOrder, engine.HostOrder} {
		for _, tc := range cases {
			t.Run(strategy.String()+"/"+tc.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					failed, second, m, failHost, hosts := runOnce(t, strategy, tc.onFailure)

					if got := hostCount - len(failed); got != tc.wantSurvivors {
						t.Fatalf("survivors = %d, want %d (failed = %v)", got, tc.wantSurvivors, failed)
					}
					assertAttempts(t, m, failHost, hosts)
					if got := second.Count(); got != tc.wantSurvivors {
						t.Fatalf("second task ran %d times, want %d (only survivors)", got, tc.wantSurvivors)
					}
				})
			})
		}
	}

	t.Run("task/abort", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			failed, second, m, failHost, hosts := runOnce(t, engine.TaskOrder, exchange.Abort)

			if len(failed) != hostCount {
				t.Fatalf("failed = %d hosts, want all %d dropped by the abort", len(failed), hostCount)
			}
			assertAttempts(t, m, failHost, hosts)
			if got := second.Count(); got != 0 {
				t.Fatalf("second task ran %d times, want 0 - task order's barrier must prevent it everywhere", got)
			}
		})
	})

	t.Run("host/abort", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			failed, _, m, failHost, hosts := runOnce(t, engine.HostOrder, exchange.Abort)

			if _, ok := failed[failHost]; !ok {
				t.Fatalf("failed = %v, want %q present - abort still drops the host that exhausted its retries", failed, failHost)
			}
			assertAttempts(t, m, failHost, hosts)
			// Host order gives no ordering promise against a mid-play
			// abort (D35), so unlike task order above, peers reaching
			// "second" before the persistent host's retries exhaust is
			// expected, not asserted against here.
		})
	})
}

// scaleCountingModule records how many times Execute ran, with no other
// behaviour - this file's own package (engine_test) cannot reach the
// internal countingModule fake the engine package's own tests use.
type scaleCountingModule struct {
	mu    sync.Mutex
	calls int
}

func (m *scaleCountingModule) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

func (m *scaleCountingModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	return &exchange.TaskRequest{Type: exchange.Execute}, nil
}

func (m *scaleCountingModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	m.mu.Lock()
	m.calls++
	m.mu.Unlock()
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Executed
	return resp, nil
}

func (m *scaleCountingModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *scaleCountingModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *scaleCountingModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
