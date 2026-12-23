package tasks

import (
	"errors"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/tasks/modules"
)

// publishOutcome turns one engine.TaskOutcome into the event it describes -
// the one place a Query/act result becomes something a Sink can render,
// instead of a bare print from inside the run loop.
func publishOutcome(bus *events.Bus, outcome engine.TaskOutcome) {
	var failure *connectError
	if errors.As(outcome.Err, &failure) {
		bus.Publish(events.HostConnectFailed{Role: outcome.Role, Task: outcome.Task, Host: outcome.Host, Err: failure.error})
		return
	}
	if outcome.Err != nil {
		bus.Publish(events.TaskFailed{Role: outcome.Role, Host: outcome.Host, Task: outcome.Task, Message: outcome.Err.Error()})
		return
	}

	resp := outcome.Response
	if resp == nil {
		bus.Publish(events.TaskFailed{Role: outcome.Role, Host: outcome.Host, Task: outcome.Task, Message: "module returned no response"})
		return
	}
	// resp.CheckMode, not the run's global --check flag, decides whether
	// this is a genuine preview (D38): a passive module dispatches in
	// full even under --check (D2), so its response never carries
	// CheckMode even though the whole run did.
	if resp.CheckMode && outcome.Request != nil && resp.Type != exchange.Failed {
		changed, _ := outcome.Result["changed"].(bool)
		bus.Publish(events.TaskCheckStatus{
			Role:            outcome.Role,
			Host:            outcome.Host,
			Task:            outcome.Task,
			Verdict:         checkVerdictFromRequest(outcome.Request.Type),
			Changes:         outcome.Request.Changes,
			PredictedChange: &changed, Message: resp.Message,
			Potential: resp.Potential,
		})
		return
	}
	cmd, stdout, stderr, rc := commandFields(resp)
	if resp.Type == exchange.Failed {
		message := failureMessage(resp)
		// A debug message is a payload, even when report.failed rejects the task.
		if _, debug := outcome.Module.(*modules.Debug); debug {
			message = "debug task reported failure"
		}
		bus.Publish(events.TaskFailed{
			Role:    outcome.Role,
			Host:    outcome.Host,
			Task:    outcome.Task,
			Message: message,
			Command: cmd,
			Stdout:  stdout,
			Stderr:  stderr,
			RC:      rc,
			Ignored: resp.Disposition == exchange.Ignore,
		})
		return
	}
	verdict := verdictFromResponse(resp.Type)
	switch outcome.Module.(type) {
	case *modules.Echo:
		if resp.Type != exchange.Skipped {
			bus.Publish(events.TaskEcho{
				Host: outcome.Host, Role: outcome.Role, Task: outcome.Task, Iteration: outcome.Iteration,
				Verdict: verdict, Message: resp.Message,
			})
			return
		}
	case *modules.Debug:
		bus.Publish(events.TaskDebug{
			Host: outcome.Host, Role: outcome.Role, Task: outcome.Task, Iteration: outcome.Iteration,
			Verdict: verdict, Message: resp.Message, Vars: resp.Presented,
		})
		return
	}
	bus.Publish(events.TaskStatus{
		Role:    outcome.Role,
		Host:    outcome.Host,
		Task:    outcome.Task,
		Verdict: verdict,
		Changes: resp.Changes,
		Command: cmd,
		Stdout:  stdout,
		Stderr:  stderr,
		RC:      rc,
	})
}

// publishDiagnostic reports a failure of structural work: an error, or a
// block that its own report.failed rejected.
func publishDiagnostic(bus *events.Bus, outcome engine.TaskOutcome) {
	failed := events.TaskFailed{Role: outcome.Role, Host: outcome.Host, Task: outcome.Task, Diagnostic: true}
	if outcome.Err != nil {
		failed.Message = outcome.Err.Error()
	} else {
		failed.Message = failureMessage(outcome.Response)
		failed.Ignored = outcome.Response.Disposition == exchange.Ignore
	}
	bus.Publish(failed)
}

// commandFields reads resp.CommandResult defensively - nil for a module
// that never ran a single command end to end (a condition skip),
// so the event it publishes never claims an invented exit code.
func commandFields(resp *exchange.TaskResponse) (cmd, stdout, stderr string, rc int) {
	if resp.CommandResult == nil {
		return "", "", "", 0
	}
	return resp.CommandResult.Cmd, resp.CommandResult.Out, resp.CommandResult.Err, resp.CommandResult.RC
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
