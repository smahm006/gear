package tasks

import (
	"time"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/tasks/modules"
)

// decorateModule wraps m with report.changed/report.failed reevaluation
// when report is set. Retry and and.errors are no longer module-level
// wrappers (D14): the engine's per-attempt loop in
// internal/engine/runner.go repeats prepare, query and dispatch itself,
// so report, wrapped here closest to the module, still reevaluates
// against every attempt's own raw result because the engine calls this
// same wrapped module again on each one.
func decorateModule(m engine.Module, report *Report) engine.Module {
	if report == nil {
		return m
	}
	return &reportPolicy{Module: m, report: report}
}

// retryPolicy resolves and's retry/delay/errors modifiers into the fields
// engine.Task uses to drive its own attempt loop (D13, D14). Safe on a nil
// *modules.And.
func retryPolicy(and *modules.And) (retries int, delay time.Duration, onFailure exchange.Disposition) {
	switch and.Policy() {
	case modules.ErrorsIgnore:
		onFailure = exchange.Ignore
	case modules.ErrorsAbort:
		onFailure = exchange.Abort
	}
	if and == nil {
		return 0, 0, onFailure
	}
	return and.Retry, and.EffectiveDelay(), onFailure
}
