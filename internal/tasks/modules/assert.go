package modules

import (
	"context"
	"fmt"
	"strings"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/secrets"
	"github.com/smahm006/gear/internal/templatex"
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

// Assert checks the selected conditions and renders its message only on failure.
type Assert struct {
	Selector   assertSelector
	Exprs      []string
	Conditions []*templatex.Condition
	Msg        string
}

// MissingAssertSelectorError reports an assertion without a selector.
type MissingAssertSelectorError struct{}

func (e *MissingAssertSelectorError) Error() string {
	return "assert: exactly one of that, all, any or none is required"
}

// MultipleAssertSelectorsError reports conflicting assertion selectors.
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
	var node *yamlx.Node
	for key, candidate := range given {
		if candidate.Kind == 0 {
			continue
		}
		if node != nil {
			return &MultipleAssertSelectorsError{}
		}
		selector, node = key, candidate
	}
	if node == nil {
		return &MissingAssertSelectorError{}
	}
	var exprs []string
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

	conditions := make([]*templatex.Condition, len(exprs))
	for i, expr := range exprs {
		condition, err := templatex.ParseCondition(expr)
		if err != nil {
			return fmt.Errorf("assert: %s[%d]: %q: %w", selector, i, expr, err)
		}
		conditions[i] = condition
	}

	if err := validateTemplate("msg", fields.Msg); err != nil {
		return err
	}
	a.Selector = selector
	a.Exprs = exprs
	a.Conditions = conditions
	a.Msg = fields.Msg
	return nil
}

// NeedsConnection reports that assertions are local.
func (a *Assert) NeedsConnection() bool { return false }

// Evaluate resolves nothing up front. Conditions and the message are resolved
// only as the assertion needs them.
func (a *Assert) Evaluate(r *templatex.Resolver, _ *secrets.Registry) (engine.Action, error) {
	return &assertAction{assert: a, resolver: r}, nil
}

type assertAction struct {
	engine.BaseAction
	assert   *Assert
	resolver *templatex.Resolver
}

func (a *assertAction) Query(context.Context, connection.Connection) (exchange.QueryResult, error) {
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsPassive}), nil
}

// Passive stops once the selector has a definitive answer.
func (a *assertAction) Passive(context.Context, connection.Connection) (*exchange.TaskResponse, error) {
	selector, exprs := a.assert.Selector, a.assert.Exprs
	for i, condition := range a.assert.Conditions {
		param := string(selector)
		if selector != selectorThat {
			param = fmt.Sprintf("%s[%d]", selector, i)
		}
		ok := a.resolver.Condition(param, condition)
		if err := a.resolver.Err(); err != nil {
			return nil, err
		}
		switch selector {
		case selectorThat:
			if !ok {
				return a.fail("assert: condition failed: " + exprs[i])
			}
		case selectorAll:
			if !ok {
				return a.fail(fmt.Sprintf("assert: all[%d] failed: %s", i, exprs[i]))
			}
		case selectorNone:
			if ok {
				return a.fail(fmt.Sprintf("assert: none[%d] matched: %s", i, exprs[i]))
			}
		case selectorAny:
			if ok {
				return &exchange.TaskResponse{Type: exchange.Validated}, nil
			}
		}
	}
	if selector == selectorAny {
		return a.fail("assert: none of any matched: " + strings.Join(exprs, ", "))
	}
	return &exchange.TaskResponse{Type: exchange.Validated}, nil
}

func (a *assertAction) fail(diagnostic string) (*exchange.TaskResponse, error) {
	message := diagnostic
	if a.assert.Msg != "" {
		rendered := a.resolver.String("msg", a.assert.Msg)
		if err := a.resolver.Err(); err != nil {
			return nil, err
		}
		message = rendered + ": " + diagnostic
	}
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Failed
	resp.Message = message
	return resp, nil
}
