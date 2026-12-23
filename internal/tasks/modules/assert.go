// Assert fails the originating host unless its conditions hold. Every
// expression is parsed and whitelist-validated once at load, through the
// same templar.Condition an ordinary with.condition uses - "not" and
// every other whitelisted helper work here exactly as they do there
// (D24). Only a failing evaluation ever renders msg, so a working
// assertion never pays for a template it does not need.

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

// assertSelector names which of that/all/any/none this assertion used.
type assertSelector string

const (
	selectorThat assertSelector = "that"
	selectorAll  assertSelector = "all"
	selectorAny  assertSelector = "any"
	selectorNone assertSelector = "none"
)

// Assert carries the single selector it was given, its parsed
// expressions in declaration order and an optional templated Msg
// rendered only on failure (D24).
type Assert struct {
	Selector   assertSelector
	Exprs      []string
	Conditions []*templar.Condition
	Msg        string
}

// MissingAssertSelectorError reports !assert with none of that, all, any
// or none given - an assertion with nothing to check is never valid
// (D24).
type MissingAssertSelectorError struct{}

func (e *MissingAssertSelectorError) Error() string {
	return "assert: exactly one of that, all, any or none is required"
}

// MultipleAssertSelectorsError reports !assert with more than one of
// that, all, any or none given - D24 requires exactly one.
type MultipleAssertSelectorsError struct{}

func (e *MultipleAssertSelectorsError) Error() string {
	return "assert: only one of that, all, any or none may be given"
}

// EmptyAssertListError reports all, any or none given as an explicit
// empty list - a selection with nothing to check is never valid, not
// even as a silent no-op.
type EmptyAssertListError struct {
	Selector assertSelector
}

func (e *EmptyAssertListError) Error() string {
	return fmt.Sprintf("assert: %s must not be an empty list", e.Selector)
}

// InvalidAssertThatError reports that given as something other than a
// single scalar expression.
type InvalidAssertThatError struct{}

func (e *InvalidAssertThatError) Error() string {
	return "assert: that must be a single condition"
}

// InvalidAssertListError reports all, any or none given as something
// other than a list of expressions.
type InvalidAssertListError struct {
	Selector assertSelector
}

func (e *InvalidAssertListError) Error() string {
	return fmt.Sprintf("assert: %s must be a list of conditions", e.Selector)
}

func (a *Assert) UnmarshalYAML(value *yamlx.Node) error {
	var fields struct {
		That yamlx.Node `yaml:"that"`
		All  yamlx.Node `yaml:"all"`
		Any  yamlx.Node `yaml:"any"`
		None yamlx.Node `yaml:"none"`
		Msg  string     `yaml:"msg"`
	}
	if err := yamlx.Decode(value, &fields); err != nil {
		return err
	}

	given := map[assertSelector]*yamlx.Node{
		selectorThat: &fields.That,
		selectorAll:  &fields.All,
		selectorAny:  &fields.Any,
		selectorNone: &fields.None,
	}
	var selector assertSelector
	var count int
	for _, s := range []assertSelector{selectorThat, selectorAll, selectorAny, selectorNone} {
		if given[s].Kind != 0 {
			selector = s
			count++
		}
	}
	switch count {
	case 0:
		return &MissingAssertSelectorError{}
	case 1:
	default:
		return &MultipleAssertSelectorsError{}
	}

	var exprs []string
	node := given[selector]
	if selector == selectorThat {
		if node.Kind != yamlx.ScalarNode || node.Tag != "!!str" {
			return &InvalidAssertThatError{}
		}
		exprs = []string{node.Value}
	} else {
		if node.Kind != yamlx.SequenceNode {
			return &InvalidAssertListError{Selector: selector}
		}
		if len(node.Content) == 0 {
			return &EmptyAssertListError{Selector: selector}
		}
		for _, item := range node.Content {
			if item.Kind != yamlx.ScalarNode || item.Tag != "!!str" {
				return &InvalidAssertListError{Selector: selector}
			}
			exprs = append(exprs, item.Value)
		}
	}

	conditions := make([]*templar.Condition, len(exprs))
	for i, expr := range exprs {
		condition, err := templar.ParseCondition(expr)
		if err != nil {
			return fmt.Errorf("assert: %s[%d]: %q: %w", selector, i, expr, err)
		}
		conditions[i] = condition
	}

	a.Selector = selector
	a.Exprs = exprs
	a.Conditions = conditions
	a.Msg = fields.Msg
	return nil
}

// Passive reports that assert never touches a managed remote host (D2):
// it only ever evaluates against the variables it is already handed.
func (a *Assert) Passive() bool { return true }

// Query always answers Execute: assert has no state to compare, the same
// reason shell's Query does (D20).
func (a *Assert) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	return &exchange.TaskRequest{Type: exchange.Execute}, nil
}

func (a *Assert) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "assert", Method: "Create"}
}

func (a *Assert) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "assert", Method: "Modify"}
}

func (a *Assert) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "assert", Method: "Remove"}
}

// Execute evaluates every condition against vars - the current per-host
// view, the same snapshot with.condition itself sees - and reports
// Failed with Disposition left at its zero value (Drop) the moment the
// selector's own form is no longer satisfiable, so and.errors' actual
// policy still applies exactly as it would to any other failed task
// (D13, D24). A condition's own evaluation error (an undefined
// reference) is a plain Go error, fatal regardless of and.errors, the
// same as any other templating failure.
func (a *Assert) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	switch a.Selector {
	case selectorThat:
		ok, err := a.Conditions[0].Eval(vars)
		if err != nil {
			return nil, err
		}
		if !ok {
			return a.fail(vars, fmt.Sprintf("assert: condition failed: %s", a.Exprs[0]))
		}
	case selectorAll:
		for i, c := range a.Conditions {
			ok, err := c.Eval(vars)
			if err != nil {
				return nil, err
			}
			if !ok {
				return a.fail(vars, fmt.Sprintf("assert: all[%d] failed: %s", i, a.Exprs[i]))
			}
		}
	case selectorAny:
		matched := false
		for _, c := range a.Conditions {
			ok, err := c.Eval(vars)
			if err != nil {
				return nil, err
			}
			if ok {
				matched = true
				break
			}
		}
		if !matched {
			return a.fail(vars, fmt.Sprintf("assert: none of any matched: %s", strings.Join(a.Exprs, ", ")))
		}
	case selectorNone:
		for i, c := range a.Conditions {
			ok, err := c.Eval(vars)
			if err != nil {
				return nil, err
			}
			if ok {
				return a.fail(vars, fmt.Sprintf("assert: none[%d] matched: %s", i, a.Exprs[i]))
			}
		}
	}
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Validated
	return resp, nil
}

// fail builds a Failed response, rendering Msg in place of defaultMsg
// only now that the assertion is known to have failed (D24) - a
// condition template already validated at load, but msg is an ordinary
// template and may reference anything in vars.
func (a *Assert) fail(vars map[string]interface{}, defaultMsg string) (*exchange.TaskResponse, error) {
	message := defaultMsg
	if a.Msg != "" {
		rendered, err := templar.Render(a.Msg, vars)
		if err != nil {
			return nil, err
		}
		message = rendered
	}
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Failed
	resp.Message = message
	return resp, nil
}
