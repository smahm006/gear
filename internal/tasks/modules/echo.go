// Echo renders an operator message and reports it unconditionally.
// Query always asks the engine to run it (D20), the same as shell's
// Query, since echo has no remote state to compare - and, being passive
// (D2), it dispatches in full under --check too (D22).

package modules

import (
	"context"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/templar"
	"github.com/smahm006/gear/internal/yamlx"
)

// Echo renders Msg against the host's current variables and surfaces it
// through its own TaskEcho event, visible at every verbosity level
// (D22) - never a remote write, so it always reports unchanged.
type Echo struct {
	Msg string
}

// MissingMsgError reports !echo with no msg - a bare !echo names the
// module but not what to say (D22).
type MissingMsgError struct{}

func (e *MissingMsgError) Error() string { return "echo: msg is required" }

func (e *Echo) UnmarshalYAML(value *yamlx.Node) error {
	var fields struct {
		Msg string `yaml:"msg"`
	}
	if err := yamlx.Decode(value, &fields); err != nil {
		return err
	}
	if fields.Msg == "" {
		return &MissingMsgError{}
	}
	e.Msg = fields.Msg
	return nil
}

// Passive reports that echo never touches a managed remote host (D2): it
// only ever renders text against the variables it is already handed.
func (e *Echo) Passive() bool { return true }

// Presents reports that echo's response is an operator message, surfaced
// through its own TaskEcho event rather than an ordinary TaskStatus
// (D22).
func (e *Echo) Presents() string { return "echo" }

// Query always answers Execute: echo has no state to compare, the same
// reason shell's Query does (D20).
func (e *Echo) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	return &exchange.TaskRequest{Type: exchange.Execute}, nil
}

func (e *Echo) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "echo", Method: "Create"}
}

func (e *Echo) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "echo", Method: "Modify"}
}

func (e *Echo) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "echo", Method: "Remove"}
}

// Execute renders Msg and reports it - always Validated (D22), since echo
// never changes anything for check mode or any other run to report.
func (e *Echo) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	message, err := templar.Render(e.Msg, vars)
	if err != nil {
		return nil, err
	}
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Validated
	resp.Message = message
	return resp, nil
}
