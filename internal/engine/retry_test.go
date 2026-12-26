package engine

import (
	"math"
	"slices"
	"sync"
	"testing"

	"github.com/smahm006/gear/internal/exchange"
)

func TestRetry(t *testing.T) {
	t.Run("repeats the query", func(t *testing.T) {
		m := &failNTimesModuleSpy{fails: 2}
		task := Task{Name: "t", Module: m, Retries: 5}
		var results []TaskOutcome
		var mu sync.Mutex

		failed := Run(t.Context(), newHosts("solo"), []Task{task}, Options{Forks: 1, Strategy: TaskOrder}, collectResults(&results, &mu))

		if len(failed) != 0 {
			t.Fatalf("failed = %v, want none", failed)
		}
		if queries, dispatches := m.Counts(); queries != 3 || dispatches != 3 {
			t.Errorf("queries = %d, dispatches = %d, want 3 of each - every attempt re-runs Query and success ends the retries", queries, dispatches)
		}
		if len(results) != 1 {
			t.Fatalf("outcomes = %d, want only the last attempt's", len(results))
		}
		if got := results[0].Response.Attempts; got != 3 {
			t.Errorf("Attempts = %d, want 3", got)
		}
		if got := results[0].Result["attempts"]; got != 3 {
			t.Errorf("result[attempts] = %v, want 3", got)
		}
	})

	t.Run("recovers from query failures", func(t *testing.T) {
		m := &failNTimesModuleSpy{queryFails: 2}
		task := Task{Name: "t", Module: m, Retries: 3}
		var outcome TaskOutcome

		failed := Run(t.Context(), newHosts("solo"), []Task{task}, Options{Forks: 1, Strategy: TaskOrder}, func(o TaskOutcome) { outcome = o })

		if len(failed) != 0 {
			t.Fatalf("failed = %v, want none", failed)
		}
		if queries, dispatches := m.Counts(); queries != 3 || dispatches != 1 {
			t.Errorf("queries = %d, dispatches = %d, want 3 and 1", queries, dispatches)
		}
		if got := outcome.Result["attempts"]; got != 3 {
			t.Errorf("result[attempts] = %v, want 3", got)
		}
	})

	for _, tc := range []struct {
		name   string
		policy exchange.Disposition
	}{
		{name: "exhausted query drops", policy: exchange.Drop},
		{name: "exhausted query ignored", policy: exchange.Ignore},
		{name: "exhausted query aborts", policy: exchange.Abort},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &failNTimesModuleSpy{queryFails: math.MaxInt}
			task := Task{Name: "t", Module: m, Retries: 2, OnFailure: tc.policy}
			var outcome TaskOutcome

			Run(t.Context(), newHosts("solo"), []Task{task}, Options{Forks: 1, Strategy: TaskOrder, CheckMode: true}, func(o TaskOutcome) { outcome = o })

			if queries, dispatches := m.Counts(); queries != 3 || dispatches != 0 {
				t.Errorf("queries = %d, dispatches = %d, want 3 and 0", queries, dispatches)
			}
			if outcome.Response.Disposition != tc.policy || outcome.Result["attempts"] != 3 {
				t.Errorf("disposition = %v, attempts = %v, want %v and 3", outcome.Response.Disposition, outcome.Result["attempts"], tc.policy)
			}
		})
	}

	t.Run("observes a partial change", func(t *testing.T) {
		m := &partialChangeModuleSpy{}
		task := Task{Name: "t", Module: m, Retries: 1}
		var outcome TaskOutcome

		failed := Run(t.Context(), newHosts("solo"), []Task{task}, Options{Forks: 1, Strategy: TaskOrder}, func(o TaskOutcome) { outcome = o })

		if len(failed) != 0 {
			t.Fatalf("failed = %v, want none - the second attempt's fresh query should see a match", failed)
		}
		if queries, creates := m.Counts(); queries != 2 || creates != 1 {
			t.Errorf("queries = %d, creates = %d, want 2 queries and no second Create", queries, creates)
		}
		if outcome.Response.Type != exchange.Validated {
			t.Errorf("response type = %v, want Validated", outcome.Response.Type)
		}
	})

	t.Run("preview reports no attempts", func(t *testing.T) {
		m := &verdictModuleSpy{verdict: exchange.NeedsExecution}
		task := Task{Name: "t", Module: m, Retries: 5}
		var outcome TaskOutcome

		Run(t.Context(), newHosts("solo"), []Task{task}, Options{Forks: 1, Strategy: TaskOrder, CheckMode: true}, func(o TaskOutcome) { outcome = o })

		if got, want := m.Calls(), []string{"Query"}; !slices.Equal(got, want) {
			t.Errorf("calls = %v, want %v - a skipped preview is never retried", got, want)
		}
		if got, ok := outcome.Result["attempts"]; ok {
			t.Errorf("result[attempts] = %v, want absent - a previewed command was never attempted", got)
		}
	})

	t.Run("exhaustion keeps an ignored failure", func(t *testing.T) {
		m := &failNTimesModuleSpy{fails: math.MaxInt}
		task := Task{Name: "t", Module: m, Retries: 5, OnFailure: exchange.Ignore}
		var outcome TaskOutcome

		failed := Run(t.Context(), newHosts("solo"), []Task{task}, Options{Forks: 1, Strategy: TaskOrder}, func(o TaskOutcome) { outcome = o })

		if len(failed) != 0 {
			t.Fatalf("failed = %v, want none - and.errors: ignore must keep the host in the play", failed)
		}
		if _, got := m.Counts(); got != 6 {
			t.Errorf("Execute calls = %d, want 6 (1 original + 5 retries)", got)
		}
		if outcome.Response.Type != exchange.Failed {
			t.Errorf("response type = %v, want Failed - ignore keeps the failure visible", outcome.Response.Type)
		}
		if outcome.Response.Disposition != exchange.Ignore {
			t.Errorf("disposition = %v, want Ignore", outcome.Response.Disposition)
		}
		if outcome.Response.Attempts != 6 {
			t.Errorf("Attempts = %d, want 6", outcome.Response.Attempts)
		}
	})
}

func TestActionIsolation(t *testing.T) {
	m := &isolationModuleSpy{}
	task := Task{Name: "t", Module: m, Retries: 1, OnFailure: exchange.Ignore}

	Run(t.Context(), newHosts("solo"), []Task{task}, Options{Forks: 1}, func(TaskOutcome) {})

	want := []string{"1:Query:1", "1:Execute:1", "2:Query:1", "2:Execute:1"}
	if !slices.Equal(m.seen, want) {
		t.Errorf("operations = %v, want %v - one fresh Action per attempt, shared by Query and Execute", m.seen, want)
	}
}
