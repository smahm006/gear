package tasks

import (
	"context"
	"errors"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/templatex"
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
	// Passive tasks run normally during a preview, so use the response's check
	// flag.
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
	command := commandResult(resp)
	truncation := events.Truncation{
		StdoutDiscarded: command.OutDiscarded,
		StderrDiscarded: command.ErrDiscarded,
		StdoutOmitted:   command.OutOmitted,
	}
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
			Command: command.Cmd,
			Stdout:  command.Out,
			Stderr:  command.Err,
			RC:      command.RC,

			Truncation: truncation,
			Ignored:    resp.Disposition == exchange.Ignore,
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
		Command: command.Cmd,
		Stdout:  command.Out,
		Stderr:  command.Err,
		RC:      command.RC,

		Truncation: truncation,
	})
}

// hidden stands in for a payload a sensitive task must not show.
const hidden = "(hidden)"

var errWithheld = errors.New("sensitive task failed, details hidden")

// withheld returns out with a sensitive task's payloads replaced, leaving the
// original for saving. It keeps names, status, attempts, exit codes and child
// stderr.
func withheld(out engine.TaskOutcome) engine.TaskOutcome {
	if !out.Sensitive {
		return out
	}
	if out.Err != nil && !safeError(out.Err) {
		out.Err = errWithheld
	}
	if out.Request != nil {
		request := *out.Request
		request.Changes = nil
		out.Request = &request
	}
	if out.Response == nil {
		return out
	}
	resp := *out.Response
	resp.Changes, resp.Error = nil, nil
	// An aggregate's message is Gear's own and repeats no payload.
	if !out.Aggregate {
		switch {
		case resp.Type == exchange.Failed:
			resp.Message = safeFailure(out.Module)
		case resp.Message != "":
			resp.Message = hidden
		}
	}
	if resp.Presented != nil {
		names := make(map[string]any, len(resp.Presented))
		for name := range resp.Presented {
			names[name] = hidden
		}
		resp.Presented = names
	}
	if resp.CommandResult != nil {
		command := *resp.CommandResult
		// A nonempty command is what makes renderers show the exit code.
		command.Cmd, command.Out, command.OutDiscarded = hidden, "", 0
		resp.CommandResult = &command
	}
	out.Response = &resp
	return out
}

// safeError reports whether err's text cannot repeat a payload: parameter
// resolution omits values, and connection and cancellation failures hold none.
func safeError(err error) bool {
	var (
		unresolved *templatex.ResolveError
		unreached  *connectError
		lost       *connection.LostError
	)
	return errors.As(err, &unresolved) || errors.As(err, &unreached) || errors.As(err, &lost) ||
		err == context.Canceled || err == context.DeadlineExceeded
}

// safeFailure explains a failed response without its custom or gathered text.
func safeFailure(module engine.Module) string {
	switch module.(type) {
	case *modules.Assert:
		return "assert: condition failed"
	case *modules.Fail:
		return "fail: explicit failure"
	default:
		return "task failed"
	}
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

// commandResult returns the zero value for a response that never ran a single
// command end to end, such as a condition skip, so its event claims no output.
func commandResult(resp *exchange.TaskResponse) exchange.CommandResult {
	if resp.CommandResult == nil {
		return exchange.CommandResult{}
	}
	return *resp.CommandResult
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
	case exchange.NeedsExecution:
		return events.CheckWouldExecute
	default:
		return events.CheckMatched
	}
}
