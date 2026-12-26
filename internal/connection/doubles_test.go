package connection

import (
	"context"

	"github.com/smahm006/gear/internal/exchange"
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
func (c *connectionSpy) Execute(ctx context.Context, command, sudo string, capture Capture) *exchange.TaskResponse {
	return exchange.NewTaskResponse()
}
