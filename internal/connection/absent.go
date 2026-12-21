package connection

import (
	"context"

	"github.com/smahm006/gear/internal/tasks/exchange"
)

// Absent answers every command without touching a machine. It
// exists for engine tests that need a Connection but must never actually
// dial, fork or write anything.
type Absent struct{}

func NewAbsent() *Absent {
	return &Absent{}
}

func (a *Absent) Execute(ctx context.Context, command string) *exchange.TaskResponse {
	response := exchange.NewTaskResponse()
	response.Type = exchange.Executed
	response.CommandResult = &exchange.CommandResult{Cmd: command, RC: 0}
	return response
}
