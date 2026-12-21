package templar

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"text/template"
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

// NonBooleanResultError reports a condition whose rendered result was
// neither "true" nor "false".
type NonBooleanResultError struct {
	Result string
}

func (e *NonBooleanResultError) Error() string {
	return fmt.Sprintf("condition must evaluate to exactly true or false, got %q", e.Result)
}

// Condition is a parsed, whitelist-validated condition ready to evaluate
// against per-host variables.
type Condition struct {
	tmpl *template.Template
}

// ParseCondition parses and validates expr, rejecting anything that is not a
// single action built from the condition whitelist. Call this at playbook
// load time, so a malformed condition fails before any host is touched.
func ParseCondition(expr string) (*Condition, error) {
	if m := controlKeyword.FindStringSubmatch(expr); m != nil {
		return nil, &DisallowedConstructError{Construct: m[1]}
	}

	trees, err := parse.Parse(conditionName, "{{"+expr+"}}", "{{", "}}", validationFuncs)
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
	if len(action.Pipe.Decl) > 0 {
		return nil, &DisallowedConstructError{Construct: "variable assignment"}
	}

	tmpl, err := template.New(conditionName).Option("missingkey=error").AddParseTree(conditionName, tree)
	if err != nil {
		return nil, &SyntaxError{Expr: expr, Err: err}
	}
	return &Condition{tmpl: tmpl}, nil
}

// Eval renders the condition against vars and reports its boolean result.
// Safe to call concurrently on the same *Condition: it clones the template
// before binding isdefined to this call's vars, so concurrent per-host
// evaluation never races on a shared func map.
func (c *Condition) Eval(vars map[string]interface{}) (bool, error) {
	tmpl, err := c.tmpl.Clone()
	if err != nil {
		return false, err
	}
	tmpl = tmpl.Funcs(map[string]any{
		"isdefined": func(name string) bool {
			_, ok := vars[name]
			return ok
		},
		"contains": containsFunc,
	})

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, vars); err != nil {
		return false, err
	}
	switch result := buf.String(); result {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, &NonBooleanResultError{Result: result}
	}
}

// containsFunc reports whether needle occurs in haystack: as a substring of
// a string, or as an element of a slice, array or map.
func containsFunc(haystack, needle any) bool {
	if s, ok := haystack.(string); ok {
		n, ok := needle.(string)
		return ok && strings.Contains(s, n)
	}

	v := reflect.ValueOf(haystack)
	switch v.Kind() {
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			if reflect.DeepEqual(v.Index(i).Interface(), needle) {
				return true
			}
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			if reflect.DeepEqual(k.Interface(), needle) {
				return true
			}
		}
	}
	return false
}
