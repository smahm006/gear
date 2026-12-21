package engine

import (
	"context"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/tasks/exchange"
)

// Module answers what needs to change and is dispatched to, never itself
// deciding to act. Query may read a host; it must never write to one -
// that split is what makes --check safe by construction rather than by
// care. The engine calls exactly one of Create, Modify, Remove or Execute,
// chosen by Query's verdict.
type Module interface {
	Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error)
	Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error)
	Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error)
	Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error)
	Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error)
}
