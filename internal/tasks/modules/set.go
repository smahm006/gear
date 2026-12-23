// Set assigns runtime variables from one pre-task snapshot. Every
// assignment is evaluated against the same host view and none of them
// commits until all of them succeed, so a bad last value never leaves a
// partial update behind (D25).

package modules

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/templar"
	"github.com/smahm006/gear/internal/yamlx"
)

// Set keeps literal inputs separate from each host's resolved assignments.
type Set struct{ Vars map[string]any }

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
		Vars map[string]any `yaml:"vars"`
	}
	if err := yamlx.Decode(value, &fields); err != nil {
		return err
	}
	if len(fields.Vars) == 0 {
		return &EmptyVarsError{}
	}
	for _, name := range slices.Sorted(maps.Keys(fields.Vars)) {
		if name == "item" || strings.HasPrefix(name, "gear_") {
			return &ReservedVarNameError{Name: name}
		}
		if err := validateSetValue(fields.Vars[name]); err != nil {
			return fmt.Errorf("vars.%s: %w", name, err)
		}
	}
	s.Vars = fields.Vars
	return nil
}

// Passive reports that set never touches a managed remote host (D2): it
// only ever evaluates against the variables it is already handed.
func (s *Set) Passive() bool { return true }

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
	for name, input := range s.Vars {
		value, err := resolveSetValue(input, vars)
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
	resp.Assignments = fields
	return resp, nil
}

// validateSetValue parses every string resolveSetValue will later resolve.
func validateSetValue(input any) error {
	switch value := input.(type) {
	case string:
		return templar.ValidateExpression(value)
	case []any:
		for _, item := range value {
			if err := validateSetValue(item); err != nil {
				return err
			}
		}
	case map[any]any:
		// A non-string key makes YAML decode the entire dictionary as
		// map[any]any, which Gear cannot resolve or publish as a dictionary.
		return fmt.Errorf("dictionary keys must be strings")
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(value)) {
			if err := validateSetValue(value[key]); err != nil {
				return err
			}
		}
	}
	return nil
}

// Resolve only source strings. A template result is already a final value.
func resolveSetValue(input any, vars map[string]any) (any, error) {
	switch value := input.(type) {
	case string:
		return templar.Resolve(value, vars)
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			resolved, err := resolveSetValue(item, vars)
			if err != nil {
				return nil, err
			}
			out[i] = resolved
		}
		return out, nil
	case map[string]any:
		out := make(map[string]any, len(value))
		for key, item := range value {
			resolved, err := resolveSetValue(item, vars)
			if err != nil {
				return nil, err
			}
			out[key] = resolved
		}
		return out, nil
	default:
		return value, nil
	}
}
