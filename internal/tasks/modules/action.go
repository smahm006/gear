package modules

import (
	"context"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/exchange"
)

// passiveAction returns a response that was fully resolved at evaluation.
type passiveAction struct {
	engine.BaseAction
	resp *exchange.TaskResponse
}

func (a *passiveAction) Query(context.Context, connection.Connection) (exchange.QueryResult, error) {
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsPassive}), nil
}

func (a *passiveAction) Passive(context.Context, connection.Connection) (*exchange.TaskResponse, error) {
	return a.resp, nil
}
