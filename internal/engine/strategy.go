package engine

// Strategy controls when hosts can advance to their next task.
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
