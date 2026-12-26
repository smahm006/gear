package modules

import (
	"regexp"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/secrets"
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

// NeedsConnection reports that inspection is local.
func (d *Debug) NeedsConnection() bool { return false }

// Evaluate snapshots the requested data for the debug event.
func (d *Debug) Evaluate(r *templatex.Resolver, _ *secrets.Registry) (engine.Action, error) {
	resp := &exchange.TaskResponse{Type: exchange.Validated}
	switch {
	case d.hasMessage || d.Msg != "":
		resp.Message = r.String("msg", d.Msg)
	case len(d.Vars) > 0:
		selected := make(map[string]any, len(d.Vars))
		for _, path := range d.Vars {
			selected[path] = variables.Copy(r.Lookup("vars", path))
		}
		resp.Presented = selected
	default:
		resp.Presented, _ = variables.Copy(r.Value("vars", "{{.}}")).(map[string]any)
	}
	if err := r.Err(); err != nil {
		return nil, err
	}
	return &passiveAction{resp: resp}, nil
}
