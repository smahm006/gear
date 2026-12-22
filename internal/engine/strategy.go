package engine

// Strategy selects how tasks are scheduled across hosts. Both share the
// same per-host-per-task dispatch in RunTask; only the scheduling in Run
// differs (D5). Named TaskOrder/HostOrder, not Lockstep/Independent, to
// match the public --execution-order/execution_order vocabulary (D32);
// Task and Host were already taken by the Task and Host struct types in
// this package.
type Strategy int

const (
	// TaskOrder runs every live host through task N before any host
	// starts task N+1.
	TaskOrder Strategy = iota
	// HostOrder runs each host through the full task list on its own
	// schedule, with no cross-host barrier.
	HostOrder
)

func (s Strategy) String() string {
	switch s {
	case TaskOrder:
		return "task"
	case HostOrder:
		return "host"
	default:
		return "unknown"
	}
}
