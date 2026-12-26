package connection

import (
	"context"

	"github.com/smahm006/gear/internal/exchange"
)

// Absent answers every command without touching a machine. Passive modules
// run against it, so a control task never dials, forks or writes anything.
type Absent struct{}

func NewAbsent() *Absent {
	return &Absent{}
}

func (a *Absent) Execute(ctx context.Context, command string, _ Capture) *exchange.TaskResponse {
	response := exchange.NewTaskResponse()
	response.Type = exchange.Executed
	response.CommandResult = &exchange.CommandResult{Cmd: command, RC: 0}
	return response
}
