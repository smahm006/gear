// Command results preserve the process exit code and output separately
// from the task outcome. A shell task can accept a nonzero exit code or
// report success without counting a change.

package exchange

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

type CommandResult struct {
	Cmd string
	Out string
	Err string
	RC  int
}

type TaskResponse struct {
	Type          Response
	Changes       []string
	Message       string
	CommandResult *CommandResult
	Error         error
	// Save holds variables a module wants written into the host's own
	// variable map once this response is delivered - e.g. shell's save:
	// foo, keyed "foo" to a nested map of "rc" and "out". Nil for a
	// module with nothing to save.
	Save map[string]interface{}
}

// NewTaskResponse returns a response whose command result defaults to a
// nonzero exit code, so a module that forgets to fill one in reads as a
// failure rather than a silent success.
func NewTaskResponse() *TaskResponse {
	return &TaskResponse{
		CommandResult: &CommandResult{RC: 1},
	}
}
