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

// RuntimeAssigner is optionally implemented by a module whose response
// Fields are the actual runtime variable names and values to commit
// directly against a host - today, only set (D25) - rather than data
// meant only for a single task's save: name.
type RuntimeAssigner interface {
	Module
	AssignsRuntime() bool
}

// AssignsRuntime reports whether m is a RuntimeAssigner that opts in.
// False for any module that does not implement the interface at all, the
// safe default: an ordinary module's Fields must never be mistaken for
// top-level variable assignments.
func AssignsRuntime(m Module) bool {
	ra, ok := m.(RuntimeAssigner)
	return ok && ra.AssignsRuntime()
}

// FactsModule is optionally implemented by a module whose response Fields
// merge into the host's gear_facts dictionary rather than a single task's
// save: name or top-level runtime variables - today, only facts (D21).
type FactsModule interface {
	Module
	GathersFacts() bool
}

// GathersFacts reports whether m is a FactsModule that opts in. False for
// any module that does not implement the interface at all, the safe
// default: an ordinary module's Fields must never be mistaken for
// gear_facts data.
func GathersFacts(m Module) bool {
	fm, ok := m.(FactsModule)
	return ok && fm.GathersFacts()
}

// PresenterModule is optionally implemented by a module whose response
// exists only to surface information to the operator - echo and debug -
// rather than to report a changed remote state (D22). Presents names
// which distinct event the caller should publish instead of an ordinary
// TaskStatus.
type PresenterModule interface {
	Module
	Presents() string
}

// Presents reports the presentation kind m opts into ("echo", "debug"),
// or the empty string for any module that does not implement
// PresenterModule at all - the safe default, since an ordinary module's
// response must never be mistaken for operator-facing presentation data.
func Presents(m Module) string {
	pm, ok := m.(PresenterModule)
	if !ok {
		return ""
	}
	return pm.Presents()
}
