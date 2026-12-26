// Package events carries typed run events to terminal and log renderers.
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
	// VerdictPotential marks a shell preview that might trigger a handler.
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
	// for instance - whose Query always asks for execution: check mode skips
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

// TaskBanner names a task before dispatch. The name is shared across hosts.
type TaskBanner struct {
	Debug bool
	Role  string
	Task  string
}

func (TaskBanner) event() {}

// Summary reports final outcome counts by host.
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
	// Potential indicates that an unexecuted command might notify a handler.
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

// Truncation counts the bytes each captured stream discarded. It lets a sink
// describe incomplete output without altering it.
type Truncation struct {
	StdoutDiscarded int
	StderrDiscarded int
	// StdoutOmitted reports that stdout was deliberately not captured.
	StdoutOmitted bool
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
	Truncation
}

func (TaskStatus) event() {}

// TaskFailed reports a host failure at every verbosity. Ignored failures still
// count toward totals.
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
	Truncation
}

func (TaskFailed) event() {}

// TaskEcho carries an operator message at every verbosity.
type TaskEcho struct {
	Verdict   Verdict
	Iteration int
	Role      string
	Host      string
	Task      string
	Message   string
}

func (TaskEcho) event() {}

// TaskDebug captures a message, selected paths or the full variable map at task
// time. Renderers hide it below -v.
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

// HostConnectFailed reports a host dropped because the connection itself
// failed, before a task could run on it or while none was. Task is empty in
// the second case.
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
