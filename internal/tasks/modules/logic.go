// Package modules implements Gear's shell module and defines its
// shared execution modifiers. The engine calls Query before choosing which
// action, if any, to run.
package modules

import (
	"github.com/smahm006/gear/internal/yamlx"
)

// With carries a task's execution modifiers: the per-host condition
// that decides whether it runs at all, the user to sudo as, the items to
// fan out over, the tags that select it for --tags, and the handler
// bookkeeping fields. subscribe/notify are validated in package tasks,
// since handlers are deferred (D11); delegate_to is parsed but not yet
// implemented.
type With struct {
	Condition  string     `yaml:"condition"`
	Sudo       string     `yaml:"sudo"`
	Items      *ItemsSpec `yaml:"items"`
	Tags       []string   `yaml:"tags"`
	DelegateTo string     `yaml:"delegate_to"`
	Subscribe  string     `yaml:"subscribe"`
}

// And carries a task's error-handling modifiers.
type And struct {
	IgnoreErrors bool   `yaml:"ignore_errors"`
	Retry        int    `yaml:"retry"`
	Delay        int    `yaml:"delay"`
	Notify       string `yaml:"notify"`
}

// ItemsSpec is with.items (D28): either an inline list, decoded as-is, or
// the name of a variable that resolves to a list at run time. A scalar
// node is a variable name; anything else decodes as the literal list.
type ItemsSpec struct {
	Literal []interface{}
	VarName string
}

// UnmarshalYAML implements custom decoding so items: foo (a variable name)
// and items: [a, b] (an inline list) both decode without one being mistaken
// for the other.
func (i *ItemsSpec) UnmarshalYAML(value *yamlx.Node) error {
	if value.Kind == yamlx.ScalarNode {
		i.VarName = value.Value
		return nil
	}
	return yamlx.Decode(value, &i.Literal)
}

// Resolve returns the concrete item list for spec against vars: the literal
// list when items was written inline, or vars[VarName] when items named a
// variable. A nil spec (with: or items: omitted) resolves to a single
// empty-string item, so a task always runs exactly once.
func (i *ItemsSpec) Resolve(vars map[string]interface{}) ([]interface{}, error) {
	if i == nil {
		return []interface{}{""}, nil
	}
	if i.VarName == "" {
		if len(i.Literal) == 0 {
			return []interface{}{""}, nil
		}
		return i.Literal, nil
	}
	value, ok := vars[i.VarName]
	if !ok {
		return nil, &UndefinedItemsVariableError{Name: i.VarName}
	}
	list, ok := value.([]interface{})
	if !ok {
		return nil, &InvalidItemsVariableError{Name: i.VarName}
	}
	return list, nil
}
