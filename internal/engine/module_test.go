package engine

import (
	"errors"
	"testing"

	"github.com/smahm006/gear/internal/exchange"
)

func TestBaseAction(t *testing.T) {
	for _, tc := range []struct {
		name      string
		verdict   exchange.Request
		operation string
	}{
		{name: "create", verdict: exchange.NeedsCreation, operation: "Create"},
		{name: "modify", verdict: exchange.NeedsModification, operation: "Modify"},
		{name: "remove", verdict: exchange.NeedsRemoval, operation: "Remove"},
		{name: "execute", verdict: exchange.NeedsExecution, operation: "Execute"},
		{name: "passive", verdict: exchange.NeedsPassive, operation: "Passive"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &queryOnlyModuleSpy{verdict: tc.verdict}
			task := Task{Name: "t", Module: m, Retries: 3, OnFailure: exchange.Ignore}
			var outcome TaskOutcome

			failed := Run(t.Context(), newHosts("solo"), []Task{task}, Options{Forks: 1}, func(o TaskOutcome) { outcome = o })

			var unsupported *UnsupportedOperationError
			if !errors.As(outcome.Err, &unsupported) || unsupported.Operation != tc.operation {
				t.Errorf("err = %v, want unsupported %s", outcome.Err, tc.operation)
			}
			if m.evaluations != 1 || len(failed) != 1 {
				t.Errorf("evaluations = %d, failed = %v, want no retry and no ignore", m.evaluations, failed)
			}
		})
	}
}
