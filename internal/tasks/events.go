package tasks

import (
	"errors"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/tasks/exchange"
)

// publishOutcome turns one engine.TaskOutcome into the event it describes -
// the one place a Query/act result becomes something a Sink can render,
// instead of a bare print from inside the run loop.
func publishOutcome(bus *events.Bus, outcome engine.TaskOutcome, checkMode bool) {
	var failure *connectError
	if errors.As(outcome.Err, &failure) {
		bus.Publish(events.HostConnectFailed{Role: outcome.Role, Task: outcome.Task, Host: outcome.Host, Err: failure.error})
		return
	}
	if outcome.Err != nil {
		bus.Publish(events.TaskFailed{Role: outcome.Role, Host: outcome.Host, Task: outcome.Task, Message: outcome.Err.Error()})
		return
	}
	if checkMode && outcome.Request != nil {
		bus.Publish(events.TaskCheckStatus{
			Role:    outcome.Role,
			Host:    outcome.Host,
			Task:    outcome.Task,
			Verdict: checkVerdictFromRequest(outcome.Request.Type),
			Changes: outcome.Request.Changes,
		})
		return
	}

	resp := outcome.Response
	if resp == nil {
		bus.Publish(events.TaskFailed{Role: outcome.Role, Host: outcome.Host, Task: outcome.Task, Message: "module returned no response"})
		return
	}
	if resp.Type == exchange.Failed {
		bus.Publish(events.TaskFailed{
			Role:    outcome.Role,
			Host:    outcome.Host,
			Task:    outcome.Task,
			Message: failureMessage(resp),
			Command: resp.CommandResult.Cmd,
			Stdout:  resp.CommandResult.Out,
			Stderr:  resp.CommandResult.Err,
			RC:      resp.CommandResult.RC,
		})
		return
	}
	bus.Publish(events.TaskStatus{
		Role:    outcome.Role,
		Host:    outcome.Host,
		Task:    outcome.Task,
		Verdict: verdictFromResponse(resp.Type),
		Changes: resp.Changes,
		Command: resp.CommandResult.Cmd,
		Stdout:  resp.CommandResult.Out,
		Stderr:  resp.CommandResult.Err,
		RC:      resp.CommandResult.RC,
	})
}

func failureMessage(resp *exchange.TaskResponse) string {
	if resp.Message != "" {
		return resp.Message
	}
	if resp.Error != nil {
		return resp.Error.Error()
	}
	return "task failed"
}

func verdictFromResponse(r exchange.Response) events.Verdict {
	switch r {
	case exchange.Validated:
		return events.VerdictOK
	case exchange.Skipped:
		return events.VerdictSkipped
	case exchange.Created, exchange.Modified, exchange.Removed, exchange.Executed:
		return events.VerdictChanged
	default:
		return events.VerdictOK
	}
}

func checkVerdictFromRequest(r exchange.Request) events.CheckVerdict {
	switch r {
	case exchange.NeedsCreation:
		return events.CheckNeedsCreation
	case exchange.NeedsModification:
		return events.CheckNeedsModification
	case exchange.NeedsRemoval:
		return events.CheckNeedsRemoval
	case exchange.Execute:
		return events.CheckWouldExecute
	default:
		return events.CheckMatched
	}
}
