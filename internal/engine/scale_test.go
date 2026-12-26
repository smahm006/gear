package engine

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

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/exchange"
)

func TestFiftyHosts(t *testing.T) {
	const forks = 4
	for _, strategy := range []Strategy{TaskOrder, HostOrder} {
		t.Run(strategy.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				hosts := make([]*Host, 50)
				for i := range hosts {
					hosts[i] = &Host{Name: fmt.Sprintf("host-%02d", i)}
				}
				// Virtual time advances only when every worker is blocked.
				// Count overlapping dials, excluding idle warm connections.
				var mu sync.Mutex
				active, peak := 0, 0
				dial := func(_ context.Context, h *Host) (bool, error) {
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
				opts := Options{Strategy: strategy, Forks: forks}
				tasks := []Task{{Name: "probe", Module: &countingModuleSpy{}, Prepare: dial}}
				seen := make(map[string]int)
				var before, after runtime.MemStats
				runtime.ReadMemStats(&before)
				failed := Run(t.Context(), hosts, tasks, opts, func(out TaskOutcome) {
					mu.Lock()
					defer mu.Unlock()
					seen[out.Host]++
				})
				runtime.ReadMemStats(&after)
				if len(failed) != 0 || peak != forks {
					t.Fatalf("peak dials = %d, failures = %v, want %d and none", peak, failed, forks)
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

func TestFiftyHostsWithRetries(t *testing.T) {
	const forks = 20
	const hostCount = 50
	const failHost = "host-00"

	cases := []struct {
		name       string
		onFailure  exchange.Disposition
		wantFailed []string
	}{
		{name: "fail", onFailure: exchange.Drop, wantFailed: []string{failHost}},
		{name: "ignore", onFailure: exchange.Ignore},
	}

	runOnce := func(t *testing.T, strategy Strategy, onFailure exchange.Disposition) (map[string]error, *handlerModuleSpy) {
		t.Helper()
		hosts := make([]*Host, hostCount)
		for i := range hosts {
			name := fmt.Sprintf("host-%02d", i)
			hosts[i] = &Host{Name: name, Conn: connection.NewAbsent(), Vars: map[string]any{"host": name}}
		}
		m := &persistentFailureModuleSpy{failHost: failHost}
		second := &handlerModuleSpy{}
		tasks := []Task{
			{Name: "first", Module: m, Retries: 5, Delay: time.Second, OnFailure: onFailure},
			{Name: "second", Module: second},
		}

		failed := Run(t.Context(), hosts, tasks, Options{Forks: forks, Strategy: strategy}, func(TaskOutcome) {})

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

	for _, strategy := range []Strategy{TaskOrder, HostOrder} {
		for _, tc := range cases {
			t.Run(strategy.String()+"/"+tc.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					failed, second := runOnce(t, strategy, tc.onFailure)

					if got := slices.Sorted(maps.Keys(failed)); !slices.Equal(got, tc.wantFailed) {
						t.Fatalf("failed hosts = %v, want %v (failed = %v)", got, tc.wantFailed, failed)
					}
					var survivors []string
					for i := range hostCount {
						if name := fmt.Sprintf("host-%02d", i); !slices.Contains(tc.wantFailed, name) {
							survivors = append(survivors, name)
						}
					}
					if got := slices.Sorted(slices.Values(second.Runs())); !slices.Equal(got, survivors) {
						t.Errorf("second task ran on %v, want once on each of %v", got, survivors)
					}
				})
			})
		}
	}

	t.Run("task/abort", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			failed, second := runOnce(t, TaskOrder, exchange.Abort)

			if len(failed) != hostCount {
				t.Fatalf("failed = %d hosts, want all %d dropped by the abort", len(failed), hostCount)
			}
			if got := len(second.Runs()); got != 0 {
				t.Fatalf("second task ran %d times, want 0 - task order's barrier must prevent it everywhere", got)
			}
		})
	})

	t.Run("host/abort", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			failed, _ := runOnce(t, HostOrder, exchange.Abort)

			if _, ok := failed[failHost]; !ok {
				t.Fatalf("failed = %v, want %q present - abort still drops the host that exhausted its retries", failed, failHost)
			}
		})
	})
}
