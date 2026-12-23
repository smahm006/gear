// Command results preserve the process exit code and output separately
// from the task outcome. A shell task can accept a nonzero exit code or
// report success without counting a change.

package exchange

import (
	"fmt"
	"strings"
)

type Response int32

const (
	Validated Response = iota
	Created
	Removed
	Modified
	Executed
	Skipped
	Failed
)

// Disposition reports what a Failed response should do to its host once
// and.errors has been applied (D13) - kept distinct from Type so the
// reported verdict (visible in saves, events and totals) never changes
// just because the host is allowed to keep going. The zero value, Drop,
// is also the only disposition a non-Failed response ever carries.
type Disposition int32

const (
	// Drop removes the host from the remaining play - the "fail" policy,
	// and the only disposition a plain Go error from a module ever
	// implies.
	Drop Disposition = iota
	// Ignore keeps the host in the play despite a Failed response.
	Ignore
	// Abort cancels every host in the current play and prevents later
	// plays from starting.
	Abort
)

// SkipReason names why a task produced no result from its module (D38).
// Reserved as a result field name alongside the other envelope keys.
type SkipReason string

const (
	// SkipCondition reports with.condition evaluating false - the task
	// never queried or connected.
	SkipCondition SkipReason = "condition"
	// SkipCheckMode reports --check suppressing a write that Query found
	// necessary - the response names what would have happened.
	SkipCheckMode SkipReason = "check_mode"
	// SkipEmptyItems reports with.items resolving to an explicit, empty
	// collection (D15) - the loop never opens a connection or queries
	// anything, distinct from with.items being omitted entirely.
	SkipEmptyItems SkipReason = "empty_items"
)

type CommandResult struct {
	Cmd string
	Out string
	Err string
	RC  int
}

type TaskResponse struct {
	Type    Response
	Changes []string
	Message string
	// CommandResult is set only by a module that actually ran one command
	// end to end (shell). Nil otherwise, including for a module that ran
	// several internal commands - inventing one from those would
	// misrepresent which command, if any, defines this result.
	CommandResult *CommandResult
	Error         error
	// SkipReason explains a Skipped response (D38); empty for every other
	// Type.
	SkipReason SkipReason
	// CheckMode reports whether this response was produced under --check.
	CheckMode bool
	// Fields holds the module's own typed data for this response - shell's
	// rc/out/err - published at the same
	// level as the common result fields once saved. Nil for a module with
	// nothing of its own to report.
	Fields map[string]interface{}
	// Assignments are host variables. Common result keys take precedence
	// in the saved envelope only.
	Assignments map[string]any
	// Presented holds a presenter module's own immutable snapshot - debug's
	// selected paths or bare variable dump (D22) - published only through
	// that module's own distinct event, never merged into Result: unlike
	// Fields, its keys are whatever the operator asked for (a dotted path,
	// an arbitrary variable name) and would otherwise collide with
	// BuildResult's reserved names and gear_ namespace check.
	Presented map[string]interface{}
	// Disposition is meaningful only when Type is Failed (D13); see its
	// own doc comment.
	Disposition Disposition
	// Attempts is the actual number of attempts a retried task took,
	// including the initial one (D1, D14). Zero for a task with no
	// and.retry configured - not every task counts attempts.
	Attempts int
	// Potential reports an unconfirmed predicted change under check mode
	// (D6): true only for a skipped preview whose originating request
	// could not be proven to change anything without actually running it -
	// a shell preview, since Query never observes state to compare, unless
	// report.changed resolves to a known false without the unavailable
	// attempt fields a real execution would have supplied. Never set for a
	// response with evidence of its own, such as a query verdict,
	// which reports its predicted change through Result's "changed"
	// instead. False for every non-preview response.
	Potential bool
}

// NewTaskResponse returns a zero-value response. Callers that run a
// command and want a safe default on an early return - today, only
// shell - build their own CommandResult explicitly; this constructor
// never invents one, so a module with no command to report never
// publishes a placeholder exit code.
func NewTaskResponse() *TaskResponse {
	return &TaskResponse{}
}

// Result is the per-host, per-task value D1 binds before any dependent
// task runs - common envelope fields alongside whichever module fields
// this response carried. A type alias, not a defined type, so it passes
// through merge.Copy's map[string]any case unchanged.
type Result = map[string]interface{}

// reservedResultFields names the common envelope keys (D1) a module must
// never reuse for its own field.
var reservedResultFields = map[string]bool{
	"changed":     true,
	"failed":      true,
	"skipped":     true,
	"changes":     true,
	"msg":         true,
	"attempts":    true,
	"results":     true,
	"skip_reason": true,
	"check_mode":  true,
}

// ReservedFieldError reports a module publishing a field name reserved
// for the common result envelope or gear's own runtime namespace - a
// module bug, not a user error.
type ReservedFieldError struct {
	Field string
}

func (e *ReservedFieldError) Error() string {
	return fmt.Sprintf("module field %q collides with a reserved result field", e.Field)
}

// changedVerdict reports whether t is one of the verdicts that actually
// wrote something - the baseline a report.changed override (D12) starts
// from before any expression runs.
func changedVerdict(t Response) bool {
	switch t {
	case Created, Modified, Removed, Executed:
		return true
	default:
		return false
	}
}

// BuildResult assembles the saved value for one task's response: the
// common D1 fields, never fabricated beyond what req and resp actually
// observed, plus resp.Fields at the same level. req is nil for a task
// skipped before Query ever ran (a false condition); it is set for every
// other response, including a check-mode preview, so a Skipped response
// with req.Type naming a would-be write reports the predicted change
// without claiming the write happened.
func BuildResult(req *TaskRequest, resp *TaskResponse) (Result, error) {
	changed := changedVerdict(resp.Type)
	if resp.Type == Skipped && req != nil && req.Type != IsMatched && req.Type != Execute {
		changed = true
	}

	result := Result{
		"changed": changed,
		"failed":  resp.Type == Failed,
		"skipped": resp.Type == Skipped,
	}
	if len(resp.Changes) > 0 {
		// Published as a YAML-native list so a later with.items or
		// template treats it like any other.
		changes := make([]any, len(resp.Changes))
		for i, change := range resp.Changes {
			changes[i] = change
		}
		result["changes"] = changes
	}
	if resp.Message != "" {
		result["msg"] = resp.Message
	}
	if resp.SkipReason != "" {
		result["skip_reason"] = string(resp.SkipReason)
	}
	if resp.CheckMode {
		result["check_mode"] = true
	}
	if resp.Attempts > 0 {
		result["attempts"] = resp.Attempts
	}
	for name, value := range resp.Assignments {
		if !reservedResultFields[name] {
			result[name] = value
		}
	}
	for field, value := range resp.Fields {
		if reservedResultFields[field] || strings.HasPrefix(field, "gear_") {
			return nil, &ReservedFieldError{Field: field}
		}
		result[field] = value
	}
	return result, nil
}
