package templar

import (
	"fmt"
	"strings"
	"text/template/parse"
)

// UndefinedPathError reports a dotted reference whose path is absent from
// vars - distinct from a present value that happens to be nil, false, zero
// or empty (D27).
type UndefinedPathError struct {
	Path string
}

func (e *UndefinedPathError) Error() string {
	return fmt.Sprintf("undefined variable %q", e.Path)
}

// UnavailableSkippedFieldError reports a dotted reference into a saved
// task result whose producing task was skipped (D38) - the field was
// never produced at all, rather than merely absent from an ordinary
// mapping, and the diagnostic says so regardless of why the task was
// skipped (a false condition, check mode, ...).
type UnavailableSkippedFieldError struct {
	Path string
}

func (e *UnavailableSkippedFieldError) Error() string {
	return fmt.Sprintf("%s is unavailable because the producing task was skipped", e.Path)
}

// Resolve evaluates text as a typed parameter (D26). When text is exactly
// one template action with no surrounding text, the result keeps its
// native type - a bool, number, string, list or mapping, including nested
// containers - evaluated through a bounded path that never stringifies the
// result and reparses it. Any other shape, including plain text with no
// actions at all, renders through Render and returns a string.
func Resolve(text string, vars map[string]interface{}) (interface{}, error) {
	trees, action, err := parseExpression(text)
	if err != nil {
		return nil, err
	}
	if action != nil {
		return evalPipe(action.Pipe, vars)
	}
	return render(text, trees, vars)
}

// ValidateExpression rejects what Resolve would reject without any variables.
func ValidateExpression(text string) error {
	_, _, err := parseExpression(text)
	return err
}

// parseExpression parses text for Resolve. action is nil unless text is
// exactly one template action.
func parseExpression(text string) (trees map[string]*parse.Tree, action *parse.ActionNode, err error) {
	trees, err = parseText("template", text)
	if err != nil {
		return nil, nil, err
	}
	nodes := trees["template"].Root.Nodes
	if len(trees) == 1 && len(nodes) == 1 {
		action, _ = nodes[0].(*parse.ActionNode)
	}
	if action != nil && hasAssignment(action.Pipe) {
		return nil, nil, &DisallowedConstructError{Construct: "variable assignment"}
	}
	return trees, action, nil
}

// evalPipe evaluates a single action's pipeline natively, chaining each
// command's result into the next as text/template's "|" does, without ever
// converting an intermediate value to text.
func evalPipe(pipe *parse.PipeNode, vars map[string]interface{}) (any, error) {
	var (
		current any
		piped   bool
	)
	for _, cmd := range pipe.Cmds {
		v, err := evalCommand(cmd, vars, current, piped)
		if err != nil {
			return nil, err
		}
		current, piped = v, true
	}
	return current, nil
}

func evalCommand(cmd *parse.CommandNode, vars map[string]interface{}, piped any, has_piped bool) (any, error) {
	if len(cmd.Args) == 0 {
		return nil, fmt.Errorf("empty command in typed expression")
	}

	ident, is_call := cmd.Args[0].(*parse.IdentifierNode)
	if !is_call {
		if len(cmd.Args) != 1 {
			return nil, fmt.Errorf("unexpected arguments in typed expression")
		}
		if has_piped {
			return nil, fmt.Errorf("cannot pipe a value into %s", describeNode(cmd.Args[0]))
		}
		return evalNode(cmd.Args[0], vars)
	}

	name := ident.Ident
	lazy := name == "and" || name == "or"
	args := make([]any, 0, len(cmd.Args))
	for _, arg := range cmd.Args[1:] {
		v, err := evalNode(arg, vars)
		if err != nil {
			return nil, err
		}
		if lazy {
			b, err := boolArg(name, v)
			if err != nil || b == (name == "or") {
				return b, err
			}
		}
		args = append(args, v)
	}
	if has_piped {
		args = append(args, piped)
	}
	if lazy {
		if len(args) == 0 {
			return nil, fmt.Errorf("%s requires at least one argument", name)
		}
		return boolArg(name, args[len(args)-1])
	}
	if name == "defined" {
		return definedFunc(vars)(args...)
	}
	fn, ok := helpers[name].(Func)
	if !ok {
		return nil, &DisallowedFunctionError{Name: name}
	}
	return fn(args...)
}

func evalNode(n parse.Node, vars map[string]interface{}) (any, error) {
	switch t := n.(type) {
	case *parse.PipeNode:
		return evalPipe(t, vars)
	case *parse.DotNode:
		return vars, nil
	case *parse.ChainNode:
		value, err := evalNode(t.Node, vars)
		if err != nil {
			return nil, err
		}
		return lookupField(value, t.Field)
	case *parse.FieldNode:
		return lookupField(vars, t.Ident)
	case *parse.StringNode:
		return t.Text, nil
	case *parse.NumberNode:
		return numberValue(t)
	case *parse.BoolNode:
		return t.True, nil
	case *parse.NilNode:
		return nil, nil
	default:
		return nil, fmt.Errorf("%s is not allowed in a typed expression", describeNode(n))
	}
}

// numberValue mirrors Go's own rule for an untyped numeric literal
// (text/template's idealConstant): the literal's syntax decides whether it
// is an int64 or a float64, rather than any value-based heuristic. "8" is
// int64(8); "8.0" is float64(8); "0755" is int64(493), Go's legacy octal
// literal for a leading zero - a typed numeric literal follows Go number
// syntax, not YAML's.
func numberValue(n *parse.NumberNode) (any, error) {
	switch {
	case n.IsComplex:
		return nil, fmt.Errorf("complex number %q is not supported in a typed expression", n.Text)
	case n.IsFloat && strings.ContainsAny(n.Text, ".eEpP"):
		return n.Float64, nil
	case n.IsInt:
		return n.Int64, nil
	case n.IsUint:
		return n.Uint64, nil
	case n.IsFloat:
		return n.Float64, nil
	default:
		return nil, fmt.Errorf("invalid number %q", n.Text)
	}
}

// Lookup reads a dotted variable path without evaluating template syntax.
func Lookup(vars map[string]any, path string) (any, error) {
	return lookupField(vars, strings.Split(path, "."))
}

// lookupField walks vars by path, erroring on the first missing segment -
// text/template's own missingkey=error behaviour for dot access, as
// opposed to defined's tolerant probe.
func lookupField(current any, path []string) (any, error) {
	for i, seg := range path {
		m, ok := current.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("cannot resolve %q on %T while looking up %q", seg, current, strings.Join(path, "."))
		}
		v, ok := m[seg]
		if !ok {
			joined := strings.Join(path[:i+1], ".")
			if unavailableOutput(m, seg) {
				return nil, &UnavailableSkippedFieldError{Path: joined}
			}
			return nil, &UndefinedPathError{Path: joined}
		}
		current = v
	}
	return current, nil
}

func describeNode(n parse.Node) string {
	switch n.(type) {
	case *parse.IdentifierNode:
		return "a bare function reference"
	case *parse.VariableNode:
		return "a template variable"
	default:
		return constructName(n.Type())
	}
}

// Only known module outputs can be unavailable. Misspelled fields on a
// skipped result still receive the ordinary undefined-path diagnostic.
func unavailableOutput(m map[string]any, field string) bool {
	if m["skipped"] != true || m["skip_reason"] == nil {
		return false
	}
	switch field {
	case "rc", "out", "err":
		return true
	}
	return false
}
