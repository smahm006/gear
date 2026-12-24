package templatex

import (
	"fmt"
	"text/template/parse"
)

const conditionName = "condition"

// DisallowedConstructError reports a control structure or multi-action shape
// a condition may not use - everything but a single whitelisted action.
type DisallowedConstructError struct {
	Construct string
}

func (e *DisallowedConstructError) Error() string {
	return fmt.Sprintf("%s is not allowed in a condition", e.Construct)
}

// DisallowedFunctionError reports a function call outside the whitelist.
type DisallowedFunctionError struct {
	Name string
}

func (e *DisallowedFunctionError) Error() string {
	return fmt.Sprintf("function %q is not allowed in a condition", e.Name)
}

// SyntaxError reports a condition text/template could not parse at all.
type SyntaxError struct {
	Expr string
	Err  error
}

func (e *SyntaxError) Error() string {
	return fmt.Sprintf("malformed condition %q: %v", e.Expr, e.Err)
}

func (e *SyntaxError) Unwrap() error { return e.Err }

// NonBooleanResultError reports a condition whose result was not a boolean.
type NonBooleanResultError struct {
	Result string
}

func (e *NonBooleanResultError) Error() string {
	return fmt.Sprintf("condition must evaluate to exactly true or false, got %q", e.Result)
}

// Condition is a parsed, whitelist-validated condition ready to evaluate
// against per-host variables.
type Condition struct {
	pipe *parse.PipeNode
}

// ParseCondition parses and validates expr, rejecting anything that is not a
// single action built from the condition whitelist. Call this at playbook
// load time, so a malformed condition fails before any host is touched.
func ParseCondition(expr string) (*Condition, error) {
	if m := controlKeyword.FindStringSubmatch(expr); m != nil {
		return nil, &DisallowedConstructError{Construct: m[1]}
	}

	trees, err := parseText(conditionName, "{{"+expr+"}}")
	if err != nil {
		if m := notDefined.FindStringSubmatch(err.Error()); m != nil {
			return nil, &DisallowedFunctionError{Name: m[1]}
		}
		return nil, &SyntaxError{Expr: expr, Err: err}
	}
	if len(trees) != 1 {
		return nil, &DisallowedConstructError{Construct: "define"}
	}
	tree := trees[conditionName]
	if len(tree.Root.Nodes) != 1 {
		return nil, &DisallowedConstructError{Construct: "multiple actions"}
	}
	action, ok := tree.Root.Nodes[0].(*parse.ActionNode)
	if !ok {
		return nil, &DisallowedConstructError{Construct: constructName(tree.Root.Nodes[0].Type())}
	}
	if hasAssignment(action.Pipe) {
		return nil, &DisallowedConstructError{Construct: "variable assignment"}
	}

	return &Condition{pipe: action.Pipe}, nil
}

// Eval evaluates the immutable pipeline against one host's variables.
func (c *Condition) Eval(vars map[string]any) (bool, error) {
	result, err := evalPipe(c.pipe, vars)
	if err != nil {
		return false, err
	}
	b, ok := result.(bool)
	if !ok {
		return false, &NonBooleanResultError{Result: fmt.Sprint(result)}
	}
	return b, nil
}

// Validate every branch, including those a guard might skip at runtime.
func hasAssignment(pipe *parse.PipeNode) bool {
	if len(pipe.Decl) > 0 {
		return true
	}
	for _, cmd := range pipe.Cmds {
		for _, arg := range cmd.Args {
			if chain, ok := arg.(*parse.ChainNode); ok {
				arg = chain.Node
			}
			if nested, ok := arg.(*parse.PipeNode); ok && hasAssignment(nested) {
				return true
			}
		}
	}
	return false
}
