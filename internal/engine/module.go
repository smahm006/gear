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

// PassiveModule is optionally implemented by a Module whose work never
// touches a managed remote host - set, assert, fail, echo and debug among
// the six control modules (D2; facts is the one exception, since discovery
// itself needs a connection). The engine dispatches a passive module's
// verdict in full even under --check (D38): there is no remote write to
// protect against, so short-circuiting it the way shell tasks are
// short-circuited would just stop local work from running at all.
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
