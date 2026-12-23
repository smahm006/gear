package engine

import "context"

// capacity limits active attempts across hosts. Retry delays and barrier waits
// consume no forks.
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
