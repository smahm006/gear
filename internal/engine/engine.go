// Package engine implements the query/act state machine: a module
// answers what needs to change, the engine decides what to do about it.
// A module never decides to act, so it cannot get idempotency wrong, and
// --check is a short-circuit after Query rather than something every
// module must remember to honour.
package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/tasks/exchange"
)

// UnknownVerdictError reports a Query verdict the engine does not know how
// to dispatch. Reachable only if a module reports a Request value outside
// the ones this package knows about - a module bug, not a user error, so
// it fails the host rather than panicking the run.
type UnknownVerdictError struct {
	Verdict exchange.Request
}

func (e *UnknownVerdictError) Error() string {
	return fmt.Sprintf("engine: unknown query verdict %v", e.Verdict)
}

// RunTask queries m, then dispatches on the verdict: Create, Modify,
// Remove or Execute, exactly one of which runs. Query may read a host; it
// never writes to one. In check mode, dispatch is skipped entirely for an
// ordinary module - the returned response is synthesised from the verdict
// alone - so check mode is safe by construction, not by care. A
// PassiveModule (D2, D38) is dispatched in full regardless: it never
// touches a managed remote host, so there is nothing for check mode to
// protect by skipping its write.
//
// RunTask returns the Query result alongside the response so callers can
// report the verdict and the differing fields even when no write
// happened.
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

// checkResponse reports what Query found without calling any write
// method - Validated when nothing differs, Skipped (naming what would
// happen) for every other verdict. checkMode is true only when the whole
// run is under --check; dispatch's own IsMatched shortcut reuses this
// for an ordinary matched result, where there is nothing to do but no
// preview is involved either.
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
