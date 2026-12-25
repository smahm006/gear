package tasks

import (
	"testing"
	"time"

	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/tasks/modules"
)

func TestTaskRetry(t *testing.T) {
	t.Run("saves attempts", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "solo")
		task := &Task{
			Name:   "t",
			Module: &flakyModuleStub{fails: 1},
			And:    &modules.And{Retry: 5},
			Save:   "result",
		}

		err := task.Run(t.Context(), rs)
		rs.Stop()

		if err != nil {
			t.Fatalf("Task.Run: %v", err)
		}
		if _, ok := rs.Status.FailedHosts["solo"]; ok {
			t.Error("solo should not be dropped - the task eventually succeeded")
		}
		result, ok := rs.Status.HostVariables["solo"]["result"].(map[string]interface{})
		if !ok {
			t.Fatalf("saved result = %#v, want a map", rs.Status.HostVariables["solo"]["result"])
		}
		if result["failed"] != false {
			t.Errorf("result[failed] = %v, want false", result["failed"])
		}
		if result["attempts"] != 2 {
			t.Errorf("result[attempts] = %v, want 2 (1 failure then success)", result["attempts"])
		}
	})

	t.Run("passes retry and delay", func(t *testing.T) {
		and := &modules.And{Retry: 5, Delay: 10}

		retries, delay, _ := retryPolicy(and)

		if retries != 5 {
			t.Errorf("retries = %d, want 5", retries)
		}
		if delay != 10*time.Second {
			t.Errorf("delay = %v, want 10s", delay)
		}
	})
}

func TestRetryPolicyDefaultsToDrop(t *testing.T) {
	_, _, got := retryPolicy(&modules.And{})

	if got != exchange.Drop {
		t.Errorf("onFailure = %v, want %v", got, exchange.Drop)
	}
}

func TestRetryPolicyNilAndHasNoRetries(t *testing.T) {
	retries, delay, _ := retryPolicy(nil)
	if retries != 0 || delay != 0 {
		t.Fatalf("retries/delay = %d/%v, want 0/0", retries, delay)
	}
}
