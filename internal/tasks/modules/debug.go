package modules

import (
	"context"
	"regexp"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/templatex"
	"github.com/smahm006/gear/internal/variables"
	"github.com/smahm006/gear/internal/yamlx"
)

// Debug snapshots selected variables, all variables or a rendered message. Hidden
// debug tasks still evaluate their inputs.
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

// MutuallyExclusiveDebugArgsError reports simultaneous vars and msg arguments.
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

// Passive allows local inspection during check mode.
func (d *Debug) Passive() bool { return true }

// Query requests inspection on every run.
func (d *Debug) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsExecution}), nil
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

// Execute snapshots the requested data for the debug event.
func (d *Debug) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Validated
	switch {
	case d.hasMessage || d.Msg != "":
		message, err := templatex.Render(d.Msg, vars)
		if err != nil {
			return nil, err
		}
		resp.Message = message
	case len(d.Vars) > 0:
		selected := make(map[string]interface{}, len(d.Vars))
		for _, path := range d.Vars {
			value, err := templatex.Lookup(vars, path)
			if err != nil {
				return nil, err
			}
			selected[path] = variables.Copy(value)
		}
		resp.Presented = selected
	default:
		resp.Presented, _ = variables.Copy(vars).(map[string]interface{})
	}
	return resp, nil
}
