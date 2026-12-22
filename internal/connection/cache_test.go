package connection

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/tasks/exchange"
)

// connectionSpy counts Connect calls, so a test can assert
// Connect dials only once no matter how many tasks ask for it.
type connectionSpy struct {
	connectCalls int
}

func (c *connectionSpy) Connect(ctx context.Context) error {
	c.connectCalls++
	return nil
}
func (c *connectionSpy) Close(ctx context.Context) error            { return nil }
func (c *connectionSpy) WhoAmI(ctx context.Context) (string, error) { return "", nil }
func (c *connectionSpy) Execute(ctx context.Context, command, sudo string) *exchange.TaskResponse {
	return exchange.NewTaskResponse()
}

func TestTargetConnectsOnlyOnce(t *testing.T) {
	cache := NewCache(&cli.Config{})
	host := inventory.NewHost("remotehost")
	fake := &connectionSpy{}
	cache.For(host).conn = fake

	for i := 0; i < 3; i++ {
		if _, err := cache.For(host).Connect(t.Context(), ""); err != nil {
			t.Fatalf("Connect: %v", err)
		}
	}
	if fake.connectCalls != 1 {
		t.Fatalf("Connect called %d times, want exactly 1", fake.connectCalls)
	}
}

func TestConnectionCacheReusesConnectionPerHost(t *testing.T) {
	cache := NewCache(&cli.Config{})
	host := inventory.NewHost("localhost")

	first := cache.For(host).conn
	second := cache.For(host).conn
	if first != second {
		t.Error("For() returned a different connection for the same host - the cache must reuse it, not rebuild it")
	}
}

func TestConnectionCacheSelectsLocalForLocalhost(t *testing.T) {
	cache := NewCache(&cli.Config{})
	conn := cache.For(inventory.NewHost("localhost")).conn
	if _, ok := conn.(*Local); !ok {
		t.Errorf("For(localhost) = %T, want *Local", conn)
	}
}

func TestConnectionCacheSelectsSSHForRemoteHost(t *testing.T) {
	cache := NewCache(&cli.Config{})
	conn := cache.For(inventory.NewHost("remotehost")).conn
	if _, ok := conn.(*SSH); !ok {
		t.Errorf("For(remotehost) = %T, want *SSH", conn)
	}
}

func TestConcurrentTargetConnect(t *testing.T) {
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
}

func TestConcurrentCacheForIsRaceFree(t *testing.T) {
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
}

// TestTargetAdmitSerializesOverlappingWork proves D35/D10: two callers -
// standing in for one host's ordinary task and another host's work
// delegated to the same target - never run between Admit and release at
// the same time, however they race to get there.
func TestTargetAdmitSerializesOverlappingWork(t *testing.T) {
	target := &Target{}
	var mu sync.Mutex
	inside := 0
	maxInside := 0
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			release, err := target.Admit(t.Context())
			if err != nil {
				t.Errorf("Admit: %v", err)
				return
			}
			mu.Lock()
			inside++
			if inside > maxInside {
				maxInside = inside
			}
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
}

func TestTargetAdmitCancelsWhileWaiting(t *testing.T) {
	target := &Target{}
	holder, err := target.Admit(t.Context())
	if err != nil {
		t.Fatalf("Admit: %v", err)
	}
	defer holder()

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		_, err := target.Admit(ctx)
		done <- err
	}()

	// Give the second Admit a chance to start waiting before cancelling,
	// so the assertion actually exercises the waiting path.
	time.Sleep(10 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		if err != context.Canceled {
			t.Fatalf("Admit = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Admit did not return after ctx cancellation")
	}
}

func TestTargetAdmitReleaseLetsNextCallerIn(t *testing.T) {
	target := &Target{}
	release, err := target.Admit(t.Context())
	if err != nil {
		t.Fatalf("Admit: %v", err)
	}

	next := make(chan error, 1)
	go func() {
		release2, err := target.Admit(t.Context())
		if err == nil {
			release2()
		}
		next <- err
	}()

	time.Sleep(10 * time.Millisecond)
	release()

	select {
	case err := <-next:
		if err != nil {
			t.Fatalf("Admit: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("second Admit never returned after release")
	}
}
