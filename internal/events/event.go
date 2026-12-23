// Package events carries a one-directional, typed stream from the engine,
// modules and connections to whatever renders a run - a plain-text writer
// today, a JSON-lines sink alongside it, a TUI later (D19). Nothing reads
// the bus back; the only reverse path is the context.Context already
// threaded for cancellation.
package events

// Event is implemented by every event kind published on the Bus. The
// unexported method confines implementations to this package, so a type
// switch over Event stays exhaustive and no caller can smuggle in an
// untyped payload.
type Event interface {
	event()
}

// Verdict names a task's outcome after the engine has acted - or, in check
// mode, after Query alone. Shared by TaskStatus and the run Summary.
type Verdict int

const (
	VerdictOK Verdict = iota
	VerdictChanged
	VerdictFailed
	VerdictSkipped
	// VerdictPotential reports a check-mode shell preview whose predicted
	// change could not be ruled out (D6) - distinct from VerdictSkipped,
	// an ordinary preview or condition skip with nothing to notify, and
	// from VerdictChanged, a preview with query evidence of its own.
	VerdictPotential
)

func (v Verdict) String() string {
	switch v {
	case VerdictOK:
		return "ok"
	case VerdictChanged:
		return "changed"
	case VerdictFailed:
		return "failed"
	case VerdictSkipped:
		return "skipped"
	case VerdictPotential:
		return "potential"
	default:
		return "unknown"
	}
}

// CheckVerdict names a module's query-time FSM verdict, reported before the
// engine decides whether to act. Distinct from Verdict, which is the
// outcome after acting.
type CheckVerdict int

const (
	CheckMatched CheckVerdict = iota
	CheckNeedsCreation
	CheckNeedsModification
	CheckNeedsRemoval
	// CheckWouldExecute reports a module with no state to query - shell,
	// for instance - whose Query always answers Execute: check mode skips
	// the call, but there is no "matched" or "differs" to report, only
	// that it would have run.
	CheckWouldExecute
)

func (v CheckVerdict) String() string {
	switch v {
	case CheckMatched:
		return "matched"
	case CheckNeedsCreation:
		return "needs_creation"
	case CheckNeedsModification:
		return "needs_modification"
	case CheckNeedsRemoval:
		return "needs_removal"
	case CheckWouldExecute:
		return "would_execute"
	default:
		return "unknown"
	}
}

// Play-scoped events carry no host - they describe the run itself, not any
// one host's result in it.

// PlaybookStart marks the beginning of a run.
type PlaybookStart struct {
	Playbook string
}

func (PlaybookStart) event() {}

// PlayStart marks the beginning of one play within the playbook.
type PlayStart struct {
	Play string
}

func (PlayStart) event() {}

// RoleStart marks the beginning of one role within a play.
type RoleStart struct {
	Role string
}

func (RoleStart) event() {}

// TaskBanner is a task's "name", printed once before it fans out to hosts.
// name is never templated (D29) precisely because this event is
// play-scoped and cannot carry a per-host value.
type TaskBanner struct {
	Debug bool
	Role  string
	Task  string
}

func (TaskBanner) event() {}

// Summary closes the run: per-host counts of ok, changed, failed and
// skipped - the evidence for the idempotency criterion.
type Summary struct {
	Counts map[string]HostCounts
}

func (Summary) event() {}

// Task-scoped events carry exactly one host.

// TaskCheckStatus reports a module's query-time verdict and which fields
// differ, before the engine decides whether to act. Rendered at -vv and
// above.
type TaskCheckStatus struct {
	Role            string
	Host            string
	Task            string
	Verdict         CheckVerdict
	PredictedChange *bool
	// Potential reports D6's "mark its possible notification as potential"
	// for a CheckWouldExecute preview (a shell task) whose report.changed
	// could not be confirmed false without running it. Meaningless for
	// every other Verdict, which already has query evidence of its own.
	Potential bool
	Message   string
	Changes   []string
}

func (TaskCheckStatus) event() {}

// Outcome resolves a preview for the summary without losing the query verdict.
func (e TaskCheckStatus) Outcome() Verdict {
	if e.Verdict == CheckWouldExecute {
		if e.Potential {
			return VerdictPotential
		}
		return VerdictSkipped
	}
	changed := e.Verdict != CheckMatched
	if e.PredictedChange != nil {
		changed = *e.PredictedChange
	}
	if changed {
		return VerdictChanged
	}
	return VerdictOK
}

// TaskStatus reports one host's outcome for a task: the verdict, which
// fields changed, the command that ran (shown at -v and above) and its
// captured output (shown at -vvv).
type TaskStatus struct {
	Role    string
	Host    string
	Task    string
	Verdict Verdict
	Changes []string
	Command string
	Stdout  string
	Stderr  string
	RC      int
}

func (TaskStatus) event() {}

// TaskFailed reports a task failure on one host. Rendered in full at every
// verbosity level - a failure is never the thing to hide behind -v.
// Ignored reports and.errors: ignore (D13): the host still carries this
// failure in events, saves and totals, but it was not dropped from the
// play.
type TaskFailed struct {
	// Diagnostic marks a failure outside a leaf attempt, such as routing
	// an already counted trigger.
	Diagnostic bool
	Role       string
	Host       string
	Task       string
	Message    string
	Command    string
	Stdout     string
	Stderr     string
	RC         int
	Ignored    bool
}

func (TaskFailed) event() {}

// TaskEcho reports !echo's rendered message for one host. Rendered at
// every verbosity level (D22): an operator message is something the task
// asked to say, never ordinary status to hide behind -v.
type TaskEcho struct {
	Verdict   Verdict
	Iteration int
	Role      string
	Host      string
	Task      string
	Message   string
}

func (TaskEcho) event() {}

// TaskDebug reports !debug's typed snapshot for one host: either the
// rendered msg, the selected dotted paths keyed by the path the task
// asked for, or - a bare !debug - the host's entire effective variable
// map. Vars is an immutable copy taken when the module ran, so a later
// task mutating the host's variables never changes what this event
// reports (D22). Hidden below -v, banner included: a debug dump is a
// deliberate drill-down, not ordinary status.
type TaskDebug struct {
	Verdict   Verdict
	Iteration int
	Role      string
	Host      string
	Task      string
	Message   string
	Vars      map[string]interface{}
}

func (TaskDebug) event() {}

// HostConnectFailed reports a host dropped before any task ran because the
// connection itself failed.
type HostConnectFailed struct {
	Role string
	Task string
	Host string
	Err  error
}

func (HostConnectFailed) event() {}

// Warning reports a nonfatal configuration issue found at load time. It is
// neither play- nor task-scoped: it names no host and affects no host's
// counts.
type Warning struct{ Message string }

func (Warning) event() {}

// NotificationPreview identifies one host's aggregate notification before delivery.
type NotificationPreview struct {
	Host, Role, Task, Name string
	Potential              bool
}

func (NotificationPreview) event() {}
