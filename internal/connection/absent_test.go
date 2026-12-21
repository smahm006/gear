package connection

import (
	"context"
	"testing"

	"github.com/smahm006/gear/internal/tasks/exchange"
)

func TestAbsentExecutesWithoutTouchingAMachine(t *testing.T) {
	var _ Connection = NewAbsent()

	resp := NewAbsent().Execute(context.Background(), "echo hi")
	if resp.Type != exchange.Executed {
		t.Errorf("Execute().Type = %v, want %v", resp.Type, exchange.Executed)
	}
	if resp.CommandResult.RC != 0 {
		t.Errorf("Execute().CommandResult.RC = %d, want 0", resp.CommandResult.RC)
	}
	if got := resp.CommandResult.Cmd; got != "echo hi" {
		t.Errorf("Execute().CommandResult.Cmd = %q, want %q", got, "echo hi")
	}
}
