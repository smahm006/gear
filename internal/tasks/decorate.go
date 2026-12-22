package tasks

import (
	"time"

	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/tasks/modules"
)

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
