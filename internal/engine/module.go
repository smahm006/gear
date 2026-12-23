package engine

import (
	"context"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/tasks/exchange"
)

// Module describes a read-only query and the actions the engine can choose from its
// verdict.
type Module interface {
	Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error)
	Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error)
	Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error)
	Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error)
	Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error)
}

// PassiveModule can run in check mode because it needs no target connection and
// cannot change managed state.
type PassiveModule interface {
	Module
	Passive() bool
}

// Passive reports whether m is a PassiveModule that opts in. False for any
// module that does not implement the interface at all - the safe default,
// since an ordinary Module must never be dispatched as if it were
// connection-free.
func Passive(m Module) bool {
	pm, ok := m.(PassiveModule)
	return ok && pm.Passive()
}
