// Package engine selects actions from read-only module queries.
package engine

import (
	"context"
	"errors"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/exchange"
)

// RunTask returns the query verdict and the outcome. In check mode it previews
// the action unless the verdict is passive. A failed query has no verdict and
// reaches no action in either mode.
func RunTask(ctx context.Context, conn connection.Connection, action Action, checkMode bool) (*exchange.TaskRequest, *exchange.TaskResponse, error) {
	result, err := action.Query(ctx, conn)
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
	if checkMode && req.Type != exchange.NeedsPassive {
		return req, checkResponse(req, true), nil
	}
	resp, err := dispatch(ctx, conn, action, req)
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

// dispatch calls the one operation named by req.Type. NeedsNothing needs no
// call at all - there is nothing left to do.
func dispatch(ctx context.Context, conn connection.Connection, action Action, req *exchange.TaskRequest) (*exchange.TaskResponse, error) {
	switch req.Type {
	case exchange.NeedsNothing:
		return checkResponse(req, false), nil
	case exchange.NeedsCreation:
		return action.Create(ctx, conn)
	case exchange.NeedsModification:
		return action.Modify(ctx, conn)
	case exchange.NeedsRemoval:
		return action.Remove(ctx, conn)
	case exchange.NeedsExecution:
		return action.Execute(ctx, conn)
	case exchange.NeedsPassive:
		return action.Passive(ctx, conn)
	default:
		return nil, &exchange.UnknownVerdictError{Verdict: req.Type}
	}
}
