// Set assigns runtime variables from one pre-task snapshot. Every
// assignment is evaluated against the same host view and none of them
// commits until all of them succeed, so a bad last value never leaves a
// partial update behind (D25).

package modules

import (
	"context"
	"fmt"
	"strings"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/templar"
	"github.com/smahm006/gear/internal/yamlx"
)

// Set carries with.vars' raw nodes, one per assigned name, so evaluation
// can recurse into nested lists and mappings and resolve a typed
// expression without first flattening it to text.
type Set struct {
	Vars map[string]*yamlx.Node
}

// EmptyVarsError reports !set with no vars at all (D25) - an assignment
// with nothing to assign is never valid, not even as a silent no-op.
type EmptyVarsError struct{}

func (e *EmptyVarsError) Error() string { return "set: vars must not be empty" }

// ReservedVarNameError reports vars assigning a gear_* name - gear's own
// runtime metadata, such as gear_sudo and gear_check_mode, must never be
// overwritten by a task (D25).
type ReservedVarNameError struct {
	Name string
}

func (e *ReservedVarNameError) Error() string {
	return fmt.Sprintf("set: vars.%s: %q is reserved", e.Name, e.Name)
}

func (s *Set) UnmarshalYAML(value *yamlx.Node) error {
	var fields struct {
		Vars yamlx.Node `yaml:"vars"`
	}
	if err := yamlx.Decode(value, &fields); err != nil {
		return err
	}
	// yamlx.Decode cannot capture a map's values as raw *yamlx.Node - the
	// mapping's own Content pairs are walked directly instead, the same
	// way findMappingValue inspects a raw node before the
	// generic decode runs.
	if fields.Vars.Kind != yamlx.MappingNode || len(fields.Vars.Content) == 0 {
		return &EmptyVarsError{}
	}
	vars := make(map[string]*yamlx.Node, len(fields.Vars.Content)/2)
	for i := 0; i+1 < len(fields.Vars.Content); i += 2 {
		name := fields.Vars.Content[i].Value
		if strings.HasPrefix(name, "gear_") {
			return &ReservedVarNameError{Name: name}
		}
		vars[name] = fields.Vars.Content[i+1]
	}
	s.Vars = vars
	return nil
}

// Passive reports that set never touches a managed remote host (D2): it
// only ever evaluates against the variables it is already handed.
func (s *Set) Passive() bool { return true }

// AssignsRuntime reports that this response's Fields are the actual
// runtime variable names and values to commit directly (D25), not a
// module's own data meant for a single task-level save: name.
func (s *Set) AssignsRuntime() bool { return true }

// Query always answers Execute: set has no remote state to compare, the
// same reason shell's Query does (D20).
func (s *Set) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	return &exchange.TaskRequest{Type: exchange.Execute}, nil
}

func (s *Set) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "set", Method: "Create"}
}

func (s *Set) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "set", Method: "Modify"}
}

func (s *Set) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "set", Method: "Remove"}
}

// Execute evaluates every assignment against vars - the same pre-task
// snapshot for all of them, regardless of mapping order - and returns
// them together only once every one of them has resolved cleanly. An
// error from any single entry returns before any of them is reported, so
// the caller never commits a partial set of assignments (D25).
func (s *Set) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	fields := make(map[string]interface{}, len(s.Vars))
	for name, node := range s.Vars {
		value, err := resolveSetValue(node, vars)
		if err != nil {
			err = fmt.Errorf("set: vars.%s: %w", name, err)
			resp := exchange.NewTaskResponse()
			resp.Type = exchange.Failed
			resp.Error = err
			return resp, err
		}
		fields[name] = value
	}
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Validated
	resp.Fields = fields
	return resp, nil
}

// resolveSetValue turns one vars entry's raw node into its committed
// value. A string scalar resolves through templar.Resolve, keeping a
// single typed expression's native type and falling back to rendered text
// for anything else (D26) - its result is never interpreted a second
// time. Every other scalar keeps the type the YAML decoder already gave
// it; lists and mappings recurse, so a template nested inside them
// resolves too.
func resolveSetValue(node *yamlx.Node, vars map[string]interface{}) (interface{}, error) {
	switch node.Kind {
	case yamlx.ScalarNode:
		if node.Tag == "!!str" {
			return templar.Resolve(node.Value, vars)
		}
		var v interface{}
		if err := yamlx.Decode(node, &v); err != nil {
			return nil, err
		}
		return v, nil
	case yamlx.SequenceNode:
		out := make([]interface{}, len(node.Content))
		for i, item := range node.Content {
			v, err := resolveSetValue(item, vars)
			if err != nil {
				return nil, err
			}
			out[i] = v
		}
		return out, nil
	case yamlx.MappingNode:
		out := make(map[string]interface{}, len(node.Content)/2)
		for i := 0; i+1 < len(node.Content); i += 2 {
			v, err := resolveSetValue(node.Content[i+1], vars)
			if err != nil {
				return nil, err
			}
			out[node.Content[i].Value] = v
		}
		return out, nil
	default:
		var v interface{}
		if err := yamlx.Decode(node, &v); err != nil {
			return nil, err
		}
		return v, nil
	}
}
