package connection

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/inventory"
)

func TestCacheFor(t *testing.T) {
	t.Run("local reuse", func(t *testing.T) {
		cache := NewCache(&cli.Config{})
		host := inventory.NewHost("localhost")

		first := cache.For(host).conn
		second := cache.For(host).conn

		if _, ok := first.(*Local); !ok {
			t.Fatalf("For(localhost) = %T, want *Local", first)
		}
		if first != second {
			t.Error("For() returned a different connection for the same host - the cache must reuse it, not rebuild it")
		}
	})

	t.Run("concurrent SSH lookups", func(t *testing.T) {
		cache := NewCache(&cli.Config{})
		var wg sync.WaitGroup

		for i := range 32 {
			wg.Go(func() {
				cache.For(inventory.NewHost(fmt.Sprintf("host-%d", i%4)))
			})
		}
		wg.Wait()

		if len(cache.targets) != 4 {
			t.Fatalf("cache has %d targets, want 4 distinct hosts", len(cache.targets))
		}
		for name, target := range cache.targets {
			if _, ok := target.conn.(*SSH); !ok {
				t.Errorf("For(%s) = %T, want *SSH", name, target.conn)
			}
		}
	})
}

func TestTargetConnect(t *testing.T) {
	t.Run("concurrent callers share one dial", func(t *testing.T) {
		spy := &connectionSpy{}
		target := &Target{conn: spy}
		var wg sync.WaitGroup

		for range 16 {
			wg.Go(func() {
				if _, err := target.Connect(t.Context(), ""); err != nil {
					t.Errorf("Connect: %v", err)
				}
			})
		}
		wg.Wait()

		if spy.connectCalls != 1 {
			t.Errorf("Connect called %d times, want 1", spy.connectCalls)
		}
	})
}

func TestTargetAdmit(t *testing.T) {
	t.Run("serialises overlapping work", func(t *testing.T) {
		// The virtual clock advances only when every contender is blocked, so
		// the holder sleeps while the others are waiting on it.
		synctest.Test(t, func(t *testing.T) {
			target := &Target{}
			// A lost release expires the waiting callers instead of hanging.
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			var mu sync.Mutex
			inside := 0
			maxInside := 0
			var wg sync.WaitGroup

			for range 8 {
				wg.Go(func() {
					release, err := target.Admit(ctx)
					if err != nil {
						t.Errorf("Admit: %v", err)
						return
					}
					mu.Lock()
					inside++
					maxInside = max(maxInside, inside)
					mu.Unlock()
					time.Sleep(time.Millisecond)
					mu.Lock()
					inside--
					mu.Unlock()
					release()
				})
			}
			wg.Wait()

			if maxInside != 1 {
				t.Fatalf("max concurrent admissions = %d, want 1 - a target must serialize overlapping work", maxInside)
			}
		})
	})

	t.Run("cancels while waiting", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			target := &Target{}
			holder, err := target.Admit(t.Context())
			if err != nil {
				t.Fatalf("Admit: %v", err)
			}
			defer holder()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				release, err := target.Admit(ctx)
				if err == nil {
					release()
				}
				done <- err
			}()
			// Returns once the second caller is blocked inside Admit.
			synctest.Wait()

			cancel()

			select {
			case err := <-done:
				if err != context.Canceled {
					t.Fatalf("Admit = %v, want context.Canceled", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("Admit did not return after ctx cancellation")
			}
		})
	})
}
