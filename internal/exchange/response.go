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

// Disposition determines whether a failure stops the host, the playbook or neither.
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

// SkipReason identifies why a task did not run.
type SkipReason string

const (
	// SkipCondition reports with.condition evaluating false - the task
	// never queried or connected.
	SkipCondition SkipReason = "condition"
	// SkipCheckMode reports --check suppressing a write that Query found
	// necessary - the response names what would have happened.
	SkipCheckMode SkipReason = "check_mode"
	// SkipEmptyItems marks a loop with no entries.
	SkipEmptyItems SkipReason = "empty_items"
)

// CommandResult holds what one command produced. Out and Err contain only
// bytes the command wrote.
type CommandResult struct {
	Cmd string
	Out string
	Err string
	RC  int
	// OutDiscarded and ErrDiscarded count the bytes read but not retained.
	OutDiscarded int
	ErrDiscarded int
	// OutOmitted reports that the caller asked for no stdout, so its discarded
	// bytes are not a truncation.
	OutOmitted bool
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
	// SkipReason explains a skipped response.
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
	// Presented snapshots the data for a presentation event.
	Presented map[string]interface{}
	// Disposition applies only to failures.
	Disposition Disposition
	// Attempts includes the initial attempt and any retries.
	Attempts int
	// Potential marks a shell preview whose notification depends on execution.
	Potential bool
}

// NewTaskResponse returns an empty response without a command result.
func NewTaskResponse() *TaskResponse {
	return &TaskResponse{}
}

// Result holds the final task outcome and module fields for one host.
type Result = map[string]interface{}

// reservedResultFields protects common fields from module overrides.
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

// changedVerdict supplies the default change status before reporting overrides.
func changedVerdict(t Response) bool {
	switch t {
	case Created, Modified, Removed, Executed:
		return true
	default:
		return false
	}
}

// BuildResult snapshots the response and rejects module fields that collide with
// common fields.
func BuildResult(req *TaskRequest, resp *TaskResponse) (Result, error) {
	changed := changedVerdict(resp.Type)
	if resp.Type == Skipped && req != nil && req.Type != NeedsNothing && req.Type != NeedsExecution {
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
