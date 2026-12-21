package connection

import (
	"context"
	"sync"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/tasks/exchange"
)

// connectionSpy counts Connect calls, so a test can assert
// Connect dials only once no matter how many tasks ask for it.
type connectionSpy struct {
	connectCalls int
}

func (c *connectionSpy) Connect(ctx context.Context) error {
	c.connectCalls++
	return nil
}
func (c *connectionSpy) Close(ctx context.Context) error            { return nil }
func (c *connectionSpy) WhoAmI(ctx context.Context) (string, error) { return "", nil }
func (c *connectionSpy) Execute(ctx context.Context, command, sudo string) *exchange.TaskResponse {
	return exchange.NewTaskResponse()
}

func TestTargetConnectsOnlyOnce(t *testing.T) {
	cache := NewCache(&cli.Config{})
	host := inventory.NewHost("remotehost")
	fake := &connectionSpy{}
	cache.For(host).conn = fake

	for i := 0; i < 3; i++ {
		if _, err := cache.For(host).Connect(t.Context(), ""); err != nil {
			t.Fatalf("Connect: %v", err)
		}
	}
	if fake.connectCalls != 1 {
		t.Fatalf("Connect called %d times, want exactly 1", fake.connectCalls)
	}
}

func TestConnectionCacheReusesConnectionPerHost(t *testing.T) {
	cache := NewCache(&cli.Config{})
	host := inventory.NewHost("localhost")

	first := cache.For(host).conn
	second := cache.For(host).conn
	if first != second {
		t.Error("For() returned a different connection for the same host - the cache must reuse it, not rebuild it")
	}
}

func TestConnectionCacheSelectsLocalForLocalhost(t *testing.T) {
	cache := NewCache(&cli.Config{})
	conn := cache.For(inventory.NewHost("localhost")).conn
	if _, ok := conn.(*Local); !ok {
		t.Errorf("For(localhost) = %T, want *Local", conn)
	}
}

func TestConnectionCacheSelectsSSHForRemoteHost(t *testing.T) {
	cache := NewCache(&cli.Config{})
	conn := cache.For(inventory.NewHost("remotehost")).conn
	if _, ok := conn.(*SSH); !ok {
		t.Errorf("For(remotehost) = %T, want *SSH", conn)
	}
}

func TestConcurrentTargetConnect(t *testing.T) {
	spy := &connectionSpy{}
	target := &Target{conn: spy}
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			if _, err := target.Connect(t.Context(), ""); err != nil {
				t.Errorf("Connect: %v", err)
			}
		})
	}
	wg.Wait()
	if spy.connectCalls != 1 {
		t.Errorf("Connect called %d times, want 1", spy.connectCalls)
	}
}
