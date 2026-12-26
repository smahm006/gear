package connection

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/inventory"
)

// Cache shares transports across a run. Its mutex protects the map only, so
// concurrent lookups never wait for a dial.
type Cache struct {
	mu      sync.Mutex
	targets map[string]*Target
	config  *cli.Config
}

func NewCache(cfg *cli.Config) *Cache {
	return &Cache{targets: make(map[string]*Target), config: cfg}
}

// WithdrawnError reports use of a target whose connection already failed. A
// withdrawn target is never dialled again by the same Cache.
type WithdrawnError struct {
	Host string
	// Cause is the first failure.
	Cause error
}

func (e *WithdrawnError) Error() string {
	return fmt.Sprintf("host %s is withdrawn for this run: %v", e.Host, e.Cause)
}

func (e *WithdrawnError) Unwrap() error { return e.Cause }

// Target serializes ordinary and delegated attempts on one inventory host. A
// separate mutex protects connection setup.
type Target struct {
	name      string
	withdrawn atomic.Pointer[WithdrawnError]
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
	t := &Target{name: host.Name}
	if host.IsLocal() {
		t.conn = NewLocal(host)
	} else {
		t.conn = NewSSH(host, c.config)
	}
	c.targets[host.Name] = t
	return t
}

// Err returns a *WithdrawnError once the target's connection has failed.
func (t *Target) Err() error {
	if err := t.withdrawn.Load(); err != nil {
		return err
	}
	return nil
}

// withdraw records the first failure and closes the transport.
func (t *Target) withdraw(ctx context.Context, cause error) {
	if t.withdrawn.CompareAndSwap(nil, &WithdrawnError{Host: t.name, Cause: cause}) {
		// The connection has already failed, so a close error adds nothing.
		_ = t.conn.Close(ctx)
	}
}

// Connect dials on first use. A failed dial withdraws the target unless the
// caller cancelled it.
func (t *Target) Connect(ctx context.Context, sudo string) (*TaskConnection, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.Err(); err != nil {
		return nil, err
	}
	if !t.connected {
		if err := t.conn.Connect(ctx); err != nil {
			if ctx.Err() == nil {
				t.withdraw(ctx, err)
			}
			return nil, err
		}
		t.connected = true
	}
	return NewTaskConnection(t, sudo), nil
}

// Execute runs a command on the transport unless the target is withdrawn, and
// withdraws it when the command finds the connection lost.
func (t *Target) Execute(ctx context.Context, command, sudo string, capture Capture) *exchange.TaskResponse {
	if err := t.Err(); err != nil {
		return notStarted(command, err)
	}
	response := t.conn.Execute(ctx, command, sudo, capture)
	var lost *LostError
	if errors.As(response.Error, &lost) {
		t.withdraw(ctx, lost)
	}
	return response
}

// Admit waits for exclusive access to the target. Call release after query and
// action, before retry delays or handlers.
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

// Close releases connected transports after the last play finishes. Withdrawn
// targets are already closed.
func (c *Cache) Close(ctx context.Context) {
	// Closing can block on the network, so it happens outside the lock.
	c.mu.Lock()
	targets := slices.Collect(maps.Values(c.targets))
	c.mu.Unlock()
	for _, t := range targets {
		if t.connected && t.Err() == nil {
			t.conn.Close(ctx)
		}
	}
}
