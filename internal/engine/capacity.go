package engine

import "context"

// capacity bounds concurrent active work - prepare, query and dispatch -
// across every host and task in one Run call (D35). A fork is held only
// while that work is actually in flight: never during a retry delay and
// never while a goroutine is merely waiting its turn at a task-order
// barrier, so a host sleeping before its next attempt never blocks an
// otherwise-eligible host from making progress.
type capacity chan struct{}

func newCapacity(forks int) capacity {
	return make(capacity, forks)
}

// acquire blocks until a fork is free or ctx is cancelled.
func (c capacity) acquire(ctx context.Context) error {
	select {
	case c <- struct{}{}:
		if err := ctx.Err(); err != nil {
			c.release()
			return err
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// release returns a fork acquired by a successful acquire.
func (c capacity) release() {
	<-c
}
