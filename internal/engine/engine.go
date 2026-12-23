// Package engine selects actions from read-only module queries.
package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/tasks/exchange"
)

// UnknownVerdictError reports an unsupported module verdict.
type UnknownVerdictError struct {
	Verdict exchange.Request
}

func (e *UnknownVerdictError) Error() string {
	return fmt.Sprintf("engine: unknown query verdict %v", e.Verdict)
}

// RunTask returns the query and its outcome. In check mode it previews the action
// unless the module is passive.
func RunTask(ctx context.Context, conn connection.Connection, m Module, vars map[string]interface{}, checkMode bool) (*exchange.TaskRequest, *exchange.TaskResponse, error) {
	req, err := m.Query(ctx, conn, vars)
	if err != nil {
		return nil, nil, err
	}
	if req == nil {
		return nil, nil, errors.New("module returned no query verdict")
	}
	if req.Type < exchange.IsMatched || req.Type > exchange.Execute {
		return req, nil, &UnknownVerdictError{Verdict: req.Type}
	}
	if err := ctx.Err(); err != nil {
		return req, nil, err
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
	if req.Type == exchange.IsMatched {
		resp.Type = exchange.Validated
		return resp
	}
	resp.Type = exchange.Skipped
	if checkMode {
		resp.SkipReason = exchange.SkipCheckMode
	}
	return resp
}

// dispatch calls the one module method named by req.Type. IsMatched needs
// no call at all - there is nothing to create, modify or remove.
func dispatch(ctx context.Context, conn connection.Connection, m Module, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	switch req.Type {
	case exchange.IsMatched:
		return checkResponse(req, false), nil
	case exchange.NeedsCreation:
		return m.Create(ctx, conn, req, vars)
	case exchange.NeedsModification:
		return m.Modify(ctx, conn, req, vars)
	case exchange.NeedsRemoval:
		return m.Remove(ctx, conn, req, vars)
	case exchange.Execute:
		return m.Execute(ctx, conn, req, vars)
	default:
		return nil, &UnknownVerdictError{Verdict: req.Type}
	}
}
