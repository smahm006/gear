package engine

import (
	"context"
	"errors"
	"math"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/smahm006/gear/internal/exchange"
)

func TestAdmission(t *testing.T) {
	t.Run("serialises the attempt", func(t *testing.T) {
		var lock, mu sync.Mutex
		inside, maxInside := 0, 0
		module := &concurrencyModuleSpy{
			enter: func() {
				mu.Lock()
				defer mu.Unlock()
				inside++
				maxInside = max(maxInside, inside)
			},
			leave: func() {
				mu.Lock()
				defer mu.Unlock()
				inside--
			},
			delay: 10 * time.Millisecond,
		}
		shared := func(context.Context, *Host, any) (func(), error) {
			lock.Lock()
			return lock.Unlock, nil
		}
		task := Task{Name: "t", Module: module, Admit: shared}
		sem := newCapacity(2)

		var wg sync.WaitGroup
		for _, name := range []string{"a", "b", "c", "d"} {
			wg.Go(func() {
				task.run(t.Context(), Host{Name: name}, false, sem, nil)
			})
		}
		wg.Wait()

		if maxInside != 1 {
			t.Errorf("max concurrent executions = %d, want 1 on a shared target", maxInside)
		}
	})

	t.Run("releases before the retry delay", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var lock sync.Mutex
			failing := &failNTimesModuleSpy{fails: math.MaxInt}
			slow := Task{Module: failing, Retries: 1, Delay: time.Hour, Admit: func(context.Context, *Host, any) (func(), error) {
				lock.Lock()
				return lock.Unlock, nil
			}}
			fast := Task{Module: &countingModuleSpy{}}
			sem := newCapacity(1)

			go slow.run(t.Context(), Host{Name: "slow"}, false, sem, nil)
			synctest.Wait()

			if !lock.TryLock() {
				t.Fatal("target still locked during the retry delay")
			}
			lock.Unlock()
			start := time.Now()
			out := fast.run(t.Context(), Host{Name: "fast"}, false, sem, nil)
			waited := time.Since(start)
			if out.Failed() || waited != 0 {
				t.Errorf("fast outcome = %+v after %v, want success without waiting out the delay", out, waited)
			}
		})
	})

	t.Run("error stops without retry", func(t *testing.T) {
		boom := errors.New("admit boom")
		module := &countingModuleSpy{}
		task := Task{Name: "t", Module: module, Retries: 3, Admit: func(context.Context, *Host, any) (func(), error) {
			return nil, boom
		}}

		out := task.run(t.Context(), Host{Name: "h"}, false, newCapacity(1), nil)

		if !errors.Is(out.Err, boom) {
			t.Errorf("out.Err = %v, want %v", out.Err, boom)
		}
		if got := module.Count(); got != 0 {
			t.Errorf("module queries = %d, want 0 after failed admission", got)
		}
	})

	t.Run("waiting holds no fork", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			gate := make(chan struct{})
			entered := make(chan struct{}, 2)
			task := Task{Module: &countingModuleSpy{}, Admit: func(_ context.Context, h *Host, _ any) (func(), error) {
				if h.Name != "free" {
					entered <- struct{}{}
					<-gate
					return func() {}, nil
				}
				// Arrive last, after both waiting hosts are inside admission.
				<-entered
				<-entered
				return func() {}, nil
			}}
			done := make(chan string, 3)

			go Run(t.Context(), newHosts("waiting1", "waiting2", "free"), []Task{task}, Options{Forks: 2}, func(out TaskOutcome) { done <- out.Host })
			synctest.Wait()

			if len(done) != 1 {
				t.Errorf("completed hosts = %d, want unrelated host to finish", len(done))
			}
			close(gate)
		})
	})

	t.Run("abort cancels waiting hosts", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			delivery := make(chan struct{})
			waiting := make(chan struct{})
			cancelled := make(chan struct{})
			module := &dispositionModuleStub{failHost: "bad", disposition: exchange.Abort}
			task := Task{Module: module, Admit: func(ctx context.Context, h *Host, _ any) (func(), error) {
				if h.Name == "waiting" {
					close(waiting)
					<-ctx.Done()
					close(cancelled)
					return nil, ctx.Err()
				}
				<-waiting
				return func() {}, nil
			}}

			// Holding delivery open means a cancel issued afterwards comes too late.
			go Run(t.Context(), newHosts("waiting", "bad"), []Task{task}, Options{Forks: 2}, func(out TaskOutcome) {
				if out.Host == "bad" {
					<-delivery
				}
			})
			synctest.Wait()

			select {
			case <-cancelled:
			default:
				t.Error("admission still waiting while abort result is being delivered")
			}
			close(delivery)
		})
	})
}

func TestTaskOrder(t *testing.T) {
	t.Run("single fork starts hosts in order despite retries", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var order string
			task := Task{
				Module:  &failNTimesModuleSpy{fails: math.MaxInt},
				Retries: 1,
				Delay:   time.Hour,
				// Prepare runs while holding the only fork, which serializes order.
				Prepare: func(_ context.Context, h *Host) (bool, error) {
					order += h.Name
					return true, nil
				},
			}

			Run(t.Context(), newHosts("a", "b", "c"), []Task{task}, Options{Forks: 1}, func(TaskOutcome) {})

			// Retries wake together, so only the first attempts have a fixed order.
			if len(order) != 6 || order[:3] != "abc" {
				t.Errorf("attempt order = %q, want abc followed by three retries", order)
			}
		})
	})
}
