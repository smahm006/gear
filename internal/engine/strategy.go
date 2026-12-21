package engine

// Strategy selects how tasks are scheduled across hosts. Both share the
// same per-host-per-task dispatch in RunTask; only the scheduling in Run
// differs (D5).
type Strategy int

const (
	// Lockstep runs every live host through task N before any host starts
	// task N+1.
	Lockstep Strategy = iota
	// Independent runs each host through the full task list on its own
	// schedule, with no cross-host barrier.
	Independent
)

func (s Strategy) String() string {
	switch s {
	case Lockstep:
		return "lockstep"
	case Independent:
		return "independent"
	default:
		return "unknown"
	}
}
