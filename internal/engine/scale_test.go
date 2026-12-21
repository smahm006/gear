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
	"github.com/smahm006/gear/internal/tasks/modules"
)

func TestFiftyHosts(t *testing.T) {
	flags, err := cli.Parse([]string{"--forks", "4"})
	if err != nil {
		t.Fatal(err)
	}
	shell, err := modules.NewShell("true", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, strategy := range []engine.Strategy{engine.Lockstep, engine.Independent} {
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
