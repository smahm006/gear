package modules

import (
	"fmt"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/secrets"
	"maps"
	"slices"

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

// NeedsConnection reports that assignments are local.
func (s *Set) NeedsConnection() bool { return false }

// Evaluate resolves every assignment against the same snapshot, so one failure
// publishes none of them.
func (s *Set) Evaluate(r *templatex.Resolver, _ *secrets.Registry) (engine.Action, error) {
	fields := make(map[string]any, len(s.Vars))
	for _, name := range slices.Sorted(maps.Keys(s.Vars)) {
		fields[name] = r.Value("vars."+name, s.Vars[name])
	}
	if err := r.Err(); err != nil {
		return nil, err
	}
	return &passiveAction{resp: &exchange.TaskResponse{Type: exchange.Validated, Assignments: fields}}, nil
}

// validateSetValue parses every string Evaluate will later resolve.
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
