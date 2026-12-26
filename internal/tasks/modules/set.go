package modules

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/templatex"
	"github.com/smahm006/gear/internal/variables"
	"github.com/smahm006/gear/internal/yamlx"
)

// Set keeps literal inputs separate from each host's resolved assignments.
type Set struct{ Vars map[string]any }

// EmptyVarsError reports an assignment without variables.
type EmptyVarsError struct{}

func (e *EmptyVarsError) Error() string { return "set: vars must not be empty" }

// ReservedVarNameError reports an assignment to an engine-owned name.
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
		if variables.IsReserved(name) {
			return &ReservedVarNameError{Name: name}
		}
		if err := validateSetValue(fields.Vars[name]); err != nil {
			return fmt.Errorf("vars.%s: %w", name, err)
		}
	}
	s.Vars = fields.Vars
	return nil
}

// Passive allows runtime assignments during check mode.
func (s *Set) Passive() bool { return true }

// Query requests evaluation on every run.
func (s *Set) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsExecution}), nil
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

// Execute evaluates all assignments against the same snapshot and publishes them
// only if all succeed.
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
		return templatex.ValidateExpression(value)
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
		return templatex.Resolve(value, vars)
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
