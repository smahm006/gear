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
	// reported records that some caller has been told of the withdrawal.
	reported atomic.Bool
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
		transport := NewSSH(host, c.config)
		// The transport has already closed itself, so only record the loss.
		transport.onLost = func(lost *LostError) { t.record(lost) }
		t.conn = transport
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

// Report is Err for a caller that will tell the user, which keeps the failure
// out of Cache.Unreported.
func (t *Target) Report() error {
	err := t.Err()
	if err != nil {
		t.reported.Store(true)
	}
	return err
}

// record keeps the first failure.
func (t *Target) record(cause error) {
	t.withdrawn.CompareAndSwap(nil, &WithdrawnError{Host: t.name, Cause: cause})
}

// withdraw records a failure that the caller is about to return, and closes
// the transport.
func (t *Target) withdraw(ctx context.Context, cause error) {
	t.record(cause)
	t.reported.Store(true)
	// The connection has already failed, so a close error adds nothing.
	_ = t.conn.Close(ctx)
}

// Unreported returns, in host order, the withdrawals that no caller has been
// told of: connections lost while nothing was using them. Each is returned
// once.
func (c *Cache) Unreported() []*WithdrawnError {
	c.mu.Lock()
	defer c.mu.Unlock()
	var lost []*WithdrawnError
	for _, name := range slices.Sorted(maps.Keys(c.targets)) {
		t := c.targets[name]
		if err := t.withdrawn.Load(); err != nil && t.reported.CompareAndSwap(false, true) {
			lost = append(lost, err)
		}
	}
	return lost
}

// Connect dials on first use. A failed dial withdraws the target unless the
// caller cancelled it.
func (t *Target) Connect(ctx context.Context, sudo string) (*TaskConnection, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.Report(); err != nil {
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
	if err := t.Report(); err != nil {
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

// Close releases connected transports after the last play finishes. A
// withdrawn transport is closed again so that its workers have stopped.
func (c *Cache) Close(ctx context.Context) {
	// Closing can block on the network, so it happens outside the lock.
	c.mu.Lock()
	targets := slices.Collect(maps.Values(c.targets))
	c.mu.Unlock()
	for _, t := range targets {
		if t.connected {
			t.conn.Close(ctx)
		}
	}
}
