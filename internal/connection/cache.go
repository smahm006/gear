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

// Cache owns the transports for a run. The play coordinator assigns
// one target to each host before starting workers.
type Cache struct {
	targets map[string]*Target
	config  *cli.Config
}

func NewCache(cfg *cli.Config) *Cache {
	return &Cache{targets: make(map[string]*Target), config: cfg}
}

// Target serializes connection attempts for one host across tasks and plays.
type Target struct {
	mu        sync.Mutex
	conn      Transport
	connected bool
}

// For selects a transport without dialing. Call on the coordinator goroutine.
func (c *Cache) For(host *inventory.Host) *Target {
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

// Close releases connected transports after the last play finishes.
func (c *Cache) Close(ctx context.Context) {
	for _, t := range c.targets {
		if t.connected {
			t.conn.Close(ctx)
		}
	}
}
