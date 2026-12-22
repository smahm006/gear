// The play coordinator selects a transport for each host before dispatch.
// Workers dial on first use under the forks cap. A successful connection
// stays open across plays until the run ends.

package connection

import (
	"context"
	"sync"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/inventory"
)

// Cache owns the transports for a run. Delegation (D10) resolves a
// target by inventory identity from inside a worker goroutine rather
// than only from the coordinator, so For is safe for concurrent callers;
// mu guards only the map itself and is never held across a dial (D35).
type Cache struct {
	mu      sync.Mutex
	targets map[string]*Target
	config  *cli.Config
}

func NewCache(cfg *cli.Config) *Cache {
	return &Cache{targets: make(map[string]*Target), config: cfg}
}

// Target serializes connection attempts for one host across tasks and
// plays, and - under D35 - one host's ordinary work against any other
// host's work delegated (D10) to it. admit is a distinct lock from mu:
// it spans a whole query/act attempt, never just the dial.
type Target struct {
	mu        sync.Mutex
	conn      Transport
	connected bool
	initGate  sync.Once
	admit     chan struct{}
}

// For selects a transport without dialing, creating it on first use.
// Safe to call from multiple goroutines at once.
func (c *Cache) For(host *inventory.Host) *Target {
	c.mu.Lock()
	defer c.mu.Unlock()
	if t := c.targets[host.Name]; t != nil {
		return t
	}
	t := &Target{}
	if host.IsLocal() {
		t.conn = NewLocal(host)
	} else {
		t.conn = NewSSH(host, c.config)
	}
	c.targets[host.Name] = t
	return t
}

// Connect dials on first use. A failed attempt may be retried in a later play.
func (t *Target) Connect(ctx context.Context, sudo string) (*TaskConnection, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.connected {
		if err := t.conn.Connect(ctx); err != nil {
			return nil, err
		}
		t.connected = true
	}
	return NewTaskConnection(t.conn, sudo), nil
}

// Admit serializes this target's ordinary and delegated work together,
// from query through action (D35, D10). It is cancellable, like
// capacity.acquire, so a host queued behind another's attempt still
// observes ctx instead of waiting it out. The returned release must run
// once that attempt's query and action have finished - never while
// retrying a delay or dispatching a handler.
func (t *Target) Admit(ctx context.Context) (func(), error) {
	t.initGate.Do(func() { t.admit = make(chan struct{}, 1) })
	select {
	case t.admit <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-t.admit
			return nil, err
		}
		return func() { <-t.admit }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Close releases connected transports after the last play finishes.
func (c *Cache) Close(ctx context.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, t := range c.targets {
		if t.connected {
			t.conn.Close(ctx)
		}
	}
}
