// Tests for D35/D10's target admission: resolved and locked before a
// fork is ever requested, released once an attempt's query and action
// finish, and never held across a retry delay.

package engine

import (
	"context"
	"sync"
	"testing"
	"time"
)

// TestAdmitWaitingDoesNotHoldAFork proves admission is acquired before
// fork acquisition, not alongside it: a host stuck waiting on Admit must
// not be occupying the one available fork, so a second host with no
// admission to wait for can still run to completion.
func TestAdmitWaitingDoesNotHoldAFork(t *testing.T) {
	sem := newCapacity(1)
	unblock := make(chan struct{})
	entered := make(chan struct{})

	blocked := Task{
		Name:   "t",
		Module: &countingModule{},
		Admit: func(ctx context.Context, h *Host) (func(), error) {
			close(entered)
			<-unblock
			return func() {}, nil
		},
	}
	free := Task{Name: "t", Module: &countingModule{}}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		blocked.run(context.Background(), Host{Name: "blocked"}, false, sem)
	}()

	<-entered
	done := make(chan struct{})
	go func() {
		free.run(context.Background(), Host{Name: "free"}, false, sem)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("a host with nothing to wait on never ran - the stuck Admit call must be holding the fork")
	}

	close(unblock)
	wg.Wait()
}

// TestAdmitSerializesTwoHostsSharingOneLock proves two hosts routed to
// the same resolved target (the ordinary/delegated overlap of D10) never
// run between Admit and release at the same time, even with forks wide
// enough to run them concurrently otherwise.
func TestAdmitSerializesTwoHostsSharingOneLock(t *testing.T) {
	sem := newCapacity(2)
	var lock sync.Mutex
	var mu sync.Mutex
	inside, maxInside := 0, 0

	shared := func(ctx context.Context, h *Host) (func(), error) {
		lock.Lock()
		mu.Lock()
		inside++
		if inside > maxInside {
			maxInside = inside
		}
		mu.Unlock()
		return func() {
			mu.Lock()
			inside--
			mu.Unlock()
			lock.Unlock()
		}, nil
	}

	task := Task{Name: "t", Module: &concurrencyModule{
		enter: func() {},
		leave: func() {},
		delay: 10 * time.Millisecond,
	}, Admit: shared}

	var wg sync.WaitGroup
	for _, name := range []string{"a", "b", "c", "d"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			task.run(context.Background(), Host{Name: name}, false, sem)
		}()
	}
	wg.Wait()

	if maxInside != 1 {
		t.Fatalf("max concurrent admissions = %d, want 1 - overlapping hosts on one target must serialize", maxInside)
	}
}

// TestAdmitReleasedBeforeRetryDelay proves a failed attempt's admission
// is released before its retry sleeps, not held across the delay -
// mirroring the fork-release guarantee the retry delay already has.
func TestAdmitReleasedBeforeRetryDelay(t *testing.T) {
	sem := newCapacity(1)
	var lock sync.Mutex
	admit := func(ctx context.Context, h *Host) (func(), error) {
		lock.Lock()
		return lock.Unlock, nil
	}

	slow := Task{Name: "t", Module: &alwaysFailsModule{}, Retries: 5, Delay: time.Hour, Admit: admit}

	done := make(chan struct{})
	go func() {
		slow.run(context.Background(), Host{Name: "slow"}, false, sem)
		close(done)
	}()

	// Give the first attempt time to fail and enter its delay.
	deadline := time.Now().Add(2 * time.Second)
	acquired := false
	for time.Now().Before(deadline) {
		if lock.TryLock() {
			acquired = true
			lock.Unlock()
			break
		}
		time.Sleep(time.Millisecond)
	}
	if !acquired {
		t.Fatal("admission lock was never released - it must not be held across the retry delay")
	}

	select {
	case <-done:
		t.Fatal("slow.run returned early - it should still be asleep in its retry delay")
	default:
	}
}

// TestAdmitErrorFailsTheAttemptWithoutRetry proves an Admit error (an
// unknown delegate target, a cancelled wait) ends the attempt loop
// outright, the same as a Prepare error - never counted as a retryable
// Failed response.
func TestAdmitErrorFailsTheAttemptWithoutRetry(t *testing.T) {
	sem := newCapacity(1)
	boom := &admitError{}
	m := &countingModule{}
	task := Task{
		Name:    "t",
		Module:  m,
		Retries: 3,
		Admit: func(ctx context.Context, h *Host) (func(), error) {
			return nil, boom
		},
	}

	out := task.run(context.Background(), Host{Name: "h"}, false, sem)

	if out.Err != boom {
		t.Fatalf("out.Err = %v, want the admit error", out.Err)
	}
	if m.Count() != 0 {
		t.Fatalf("module queried %d times, want 0 - admission failed before the module ever ran", m.Count())
	}
}

type admitError struct{}

func (e *admitError) Error() string { return "admit boom" }

// TestAdmitCancellationWhileWaitingStopsTheAttempt proves a host
// cancelled while queued in Admit is reported with ctx's error, the
// same as a cancellation during fork acquisition or a retry delay.
func TestAdmitCancellationWhileWaitingStopsTheAttempt(t *testing.T) {
	sem := newCapacity(1)
	ctx, cancel := context.WithCancel(context.Background())
	entered := make(chan struct{})
	task := Task{
		Name:   "t",
		Module: &countingModule{},
		Admit: func(ctx context.Context, h *Host) (func(), error) {
			close(entered)
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}

	done := make(chan TaskOutcome, 1)
	go func() {
		done <- task.run(ctx, Host{Name: "h"}, false, sem)
	}()

	<-entered
	cancel()

	select {
	case out := <-done:
		if out.Err != context.Canceled {
			t.Fatalf("out.Err = %v, want context.Canceled", out.Err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("task.run did not return after ctx cancellation while waiting on Admit")
	}
}
