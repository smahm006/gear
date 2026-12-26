package engine

import (
	"context"
	"fmt"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/secrets"
	"github.com/smahm006/gear/internal/templatex"
)

// Module is a task's validated configuration. Every host shares it, so it holds
// no execution state.
type Module interface {
	// NeedsConnection reports whether the module reaches its target.
	NeedsConnection() bool
	// Evaluate resolves the module's parameters into an Action for one attempt
	// on one host.
	Evaluate(r *templatex.Resolver, registry *secrets.Registry) (Action, error)
}

// Action is one attempt's private state. Query is read-only and its verdict
// selects at most one of the other operations.
type Action interface {
	Query(ctx context.Context, conn connection.Connection) (exchange.QueryResult, error)
	Create(ctx context.Context, conn connection.Connection) (*exchange.TaskResponse, error)
	Modify(ctx context.Context, conn connection.Connection) (*exchange.TaskResponse, error)
	Remove(ctx context.Context, conn connection.Connection) (*exchange.TaskResponse, error)
	Execute(ctx context.Context, conn connection.Connection) (*exchange.TaskResponse, error)
	// Passive does work that cannot change managed state, so it also runs in
	// check mode.
	Passive(ctx context.Context, conn connection.Connection) (*exchange.TaskResponse, error)
}

// UnsupportedOperationError reports a verdict naming an operation the Action
// does not implement, which is a defect in the module.
type UnsupportedOperationError struct {
	Operation string
}

func (e *UnsupportedOperationError) Error() string {
	return fmt.Sprintf("engine: module does not support %s", e.Operation)
}

// BaseAction is embedded by Actions to reject the operations they do not
// support. It leaves Query to the embedding type.
type BaseAction struct{}

func (BaseAction) Create(context.Context, connection.Connection) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedOperationError{Operation: "Create"}
}

func (BaseAction) Modify(context.Context, connection.Connection) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedOperationError{Operation: "Modify"}
}

func (BaseAction) Remove(context.Context, connection.Connection) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedOperationError{Operation: "Remove"}
}

func (BaseAction) Execute(context.Context, connection.Connection) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedOperationError{Operation: "Execute"}
}

func (BaseAction) Passive(context.Context, connection.Connection) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedOperationError{Operation: "Passive"}
}
