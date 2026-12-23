package tasks

import (
	"time"

	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/tasks/modules"
)

// retryPolicy translates retry, delay and error settings for the scheduler.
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
