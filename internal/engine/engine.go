// Package engine selects actions from read-only module queries.
package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/exchange"
)

// UnavailableVerdictError reports a verdict that no module operation serves.
type UnavailableVerdictError struct {
	Verdict exchange.Request
}

func (e *UnavailableVerdictError) Error() string {
	return fmt.Sprintf("engine: no operation for query verdict %v", e.Verdict)
}

// RunTask returns the query verdict and the outcome. In check mode it previews
// the action unless the module is passive. A failed query has no verdict and
// reaches no action in either mode.
func RunTask(ctx context.Context, conn connection.Connection, m Module, vars map[string]interface{}, checkMode bool) (*exchange.TaskRequest, *exchange.TaskResponse, error) {
	result, err := m.Query(ctx, conn, vars)
	if err != nil {
		return nil, nil, err
	}
	req, failure, err := result.Resolve()
	if err != nil {
		return nil, nil, err
	}
	if err := ctx.Err(); err != nil {
		return req, nil, err
	}
	if failure != nil {
		resp := *failure
		resp.CheckMode = checkMode
		// Incomplete discovery never assigns variables.
		resp.Assignments = nil
		return nil, &resp, nil
	}
	if req.Type == exchange.NeedsPassive {
		return req, nil, &UnavailableVerdictError{Verdict: req.Type}
	}
	if checkMode && !Passive(m) {
		return req, checkResponse(req, true), nil
	}
	resp, err := dispatch(ctx, conn, m, req, vars)
	if err == nil {
		if resp == nil {
			return req, nil, errors.New("module returned no response")
		}
		err = resp.Error
	}
	return req, resp, err
}

// checkResponse preserves the query observations for both previews and ordinary
// matches.
func checkResponse(req *exchange.TaskRequest, checkMode bool) *exchange.TaskResponse {
	resp := exchange.NewTaskResponse()
	resp.Changes = req.Changes
	resp.Fields = req.Observed
	resp.CheckMode = checkMode
	if req.Type == exchange.NeedsNothing {
		resp.Type = exchange.Validated
		return resp
	}
	resp.Type = exchange.Skipped
	if checkMode {
		resp.SkipReason = exchange.SkipCheckMode
	}
	return resp
}

// dispatch calls the one module method named by req.Type. NeedsNothing needs
// no call at all - there is nothing to create, modify or remove.
func dispatch(ctx context.Context, conn connection.Connection, m Module, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	switch req.Type {
	case exchange.NeedsNothing:
		return checkResponse(req, false), nil
	case exchange.NeedsCreation:
		return m.Create(ctx, conn, req, vars)
	case exchange.NeedsModification:
		return m.Modify(ctx, conn, req, vars)
	case exchange.NeedsRemoval:
		return m.Remove(ctx, conn, req, vars)
	case exchange.NeedsExecution:
		return m.Execute(ctx, conn, req, vars)
	default:
		return nil, &UnavailableVerdictError{Verdict: req.Type}
	}
}
