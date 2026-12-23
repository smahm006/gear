// Debug inspects the current effective host variable map: a bare !debug
// dumps all of it, vars selects one or more dotted paths out of it and
// msg renders a templated message instead - whichever was asked for, the
// module surfaces an immutable typed snapshot through its own TaskDebug
// event (D22). Verbosity only gates rendering; validation and dispatch
// here never depend on it, so a bad selector still fails the host even
// when the output it would have produced is suppressed below -v.
//
// Rendered commands, saved results and this module's own dumps can all
// expose credentials or other sensitive data (D28) - verbosity is a
// display control, not a confidentiality boundary. Keep fixtures and
// examples synthetic.

package modules

import (
	"context"
	"regexp"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/merge"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/templar"
	"github.com/smahm006/gear/internal/yamlx"
)

// Debug carries vars - the dotted paths selected out of the host's
// variable map, without their leading dot - and msg, a templated message
// rendered instead of any selection. Omitting both selects the entire map.
type Debug struct {
	Vars       []string
	Msg        string
	hasMessage bool
}

// InvalidDebugVarsError reports vars given as something other than a
// single dotted path or a list of them.
type InvalidDebugVarsError struct{}

func (e *InvalidDebugVarsError) Error() string {
	return "debug: vars must be a single dotted path or a list of them"
}

// EmptyDebugVarsError reports vars given as an explicit empty list - a
// selection with nothing to select is never valid, not even as a silent
// no-op.
type EmptyDebugVarsError struct{}

func (e *EmptyDebugVarsError) Error() string { return "debug: vars must not be an empty list" }

// MutuallyExclusiveDebugArgsError reports vars and msg both supplied
// (D22) - debug either selects paths out of the variable map or renders
// its own message, never both at once.
type MutuallyExclusiveDebugArgsError struct{}

func (e *MutuallyExclusiveDebugArgsError) Error() string {
	return "debug: vars and msg are mutually exclusive"
}

var debugPath = regexp.MustCompile(`^[[:alnum:]_-]+(\.[[:alnum:]_-]+)*$`)

func (d *Debug) UnmarshalYAML(value *yamlx.Node) error {
	var fields struct {
		Vars yamlx.Node `yaml:"vars"`
		Msg  string     `yaml:"msg"`
	}
	if err := yamlx.Decode(value, &fields); err != nil {
		return err
	}

	has_message := findMappingValue(value, "msg") != nil
	if fields.Vars.Kind != 0 && has_message {
		return &MutuallyExclusiveDebugArgsError{}
	}
	var paths []string
	if fields.Vars.Kind != 0 {
		nodes := []*yamlx.Node{&fields.Vars}
		if fields.Vars.Kind == yamlx.SequenceNode {
			nodes = fields.Vars.Content
		}
		if len(nodes) == 0 {
			return &EmptyDebugVarsError{}
		}
		for _, node := range nodes {
			if node.Tag != "!!str" || !debugPath.MatchString(node.Value) {
				return &InvalidDebugVarsError{}
			}
			paths = append(paths, node.Value)
		}
	}
	if err := validateTemplate("msg", fields.Msg); err != nil {
		return err
	}
	d.hasMessage = has_message
	d.Vars = paths
	d.Msg = fields.Msg
	return nil
}

// Passive reports that debug never touches a managed remote host (D2):
// it only ever inspects the variables it is already handed.
func (d *Debug) Passive() bool { return true }

// Query always answers Execute: debug has no state to compare, the same
// reason shell's Query does (D20).
func (d *Debug) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	return &exchange.TaskRequest{Type: exchange.Execute}, nil
}

func (d *Debug) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "debug", Method: "Create"}
}

func (d *Debug) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "debug", Method: "Modify"}
}

func (d *Debug) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "debug", Method: "Remove"}
}

// Execute resolves whichever form was requested and reports it - always
// Validated (D22), since debug never changes anything for check mode or
// any other run to report. A selected path that is absent from vars
// fails the host with templar's own UndefinedPathError, the same
// diagnostic a template would give, rather than a silent omission.
func (d *Debug) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Validated
	switch {
	case d.hasMessage || d.Msg != "":
		message, err := templar.Render(d.Msg, vars)
		if err != nil {
			return nil, err
		}
		resp.Message = message
	case len(d.Vars) > 0:
		selected := make(map[string]interface{}, len(d.Vars))
		for _, path := range d.Vars {
			value, err := templar.Lookup(vars, path)
			if err != nil {
				return nil, err
			}
			selected[path] = merge.Copy(value)
		}
		resp.Presented = selected
	default:
		resp.Presented, _ = merge.Copy(vars).(map[string]interface{})
	}
	return resp, nil
}
