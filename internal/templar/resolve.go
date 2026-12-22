package templar

import (
	"fmt"
	"strings"
	"text/template"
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

// Resolve evaluates text as a typed parameter (D26). When text is exactly
// one template action with no surrounding text, the result keeps its
// native type - a bool, number, string, list or mapping, including nested
// containers - evaluated through a bounded path that never stringifies the
// result and reparses it. Any other shape, including plain text with no
// actions at all, renders through Render and returns a string.
func Resolve(text string, vars map[string]interface{}) (interface{}, error) {
	action, err := singleAction(text, vars)
	if err != nil {
		return nil, err
	}
	if action == nil {
		return Render(text, vars)
	}
	if len(action.Pipe.Decl) > 0 {
		return nil, &DisallowedConstructError{Construct: "variable assignment"}
	}
	return evalPipe(action.Pipe, vars, resolveFuncs(vars))
}

// singleAction parses text with the full template engine - so genuine
// text/template builtins and the shared whitelist parse exactly as they
// would for Render - and returns its sole action node when text is exactly
// one action spanning the whole string. It returns a nil action, not an
// error, for plain text or an action mixed with surrounding text, telling
// Resolve to fall back to Render for those shapes.
func singleAction(text string, vars map[string]interface{}) (*parse.ActionNode, error) {
	tmpl, err := template.New("resolve").Option("missingkey=error").Funcs(templateFuncs(vars)).Parse(text)
	if err != nil {
		return nil, err
	}
	nodes := tmpl.Root.Nodes
	if len(nodes) != 1 {
		return nil, nil
	}
	action, ok := nodes[0].(*parse.ActionNode)
	if !ok {
		return nil, nil
	}
	return action, nil
}

// evalPipe evaluates a single action's pipeline natively, chaining each
// command's result into the next as text/template's "|" does, without ever
// converting an intermediate value to text.
func evalPipe(pipe *parse.PipeNode, vars map[string]interface{}, fns map[string]any) (any, error) {
	var (
		current any
		piped   bool
	)
	for _, cmd := range pipe.Cmds {
		v, err := evalCommand(cmd, vars, fns, current, piped)
		if err != nil {
			return nil, err
		}
		current, piped = v, true
	}
	return current, nil
}

func evalCommand(cmd *parse.CommandNode, vars map[string]interface{}, fns map[string]any, piped any, hasPiped bool) (any, error) {
	if len(cmd.Args) == 0 {
		return nil, fmt.Errorf("empty command in typed expression")
	}

	ident, isCall := cmd.Args[0].(*parse.IdentifierNode)
	if !isCall {
		if len(cmd.Args) != 1 {
			return nil, fmt.Errorf("unexpected arguments in typed expression")
		}
		if hasPiped {
			return nil, fmt.Errorf("cannot pipe a value into %s", describeNode(cmd.Args[0]))
		}
		return evalNode(cmd.Args[0], vars, fns)
	}

	fn, ok := fns[ident.Ident].(Func)
	if !ok {
		return nil, &DisallowedFunctionError{Name: ident.Ident}
	}

	// and/or short-circuit: a guard such as `and (defined "cpu") (eq
	// .cpu.changed true)` must never evaluate .cpu.changed once the guard
	// has already failed, so these two bypass the eager, evaluate-every-
	// argument path below rather than relying on andFunc/orFunc, which
	// only see already-evaluated values.
	if !hasPiped && len(cmd.Args) == 3 && (ident.Ident == "and" || ident.Ident == "or") {
		return evalShortCircuit(ident.Ident, cmd.Args[1], cmd.Args[2], vars, fns)
	}

	args := make([]any, 0, len(cmd.Args))
	for _, a := range cmd.Args[1:] {
		v, err := evalNode(a, vars, fns)
		if err != nil {
			return nil, err
		}
		args = append(args, v)
	}
	if hasPiped {
		args = append(args, piped)
	}
	return fn(args...)
}

func evalShortCircuit(op string, left, right parse.Node, vars map[string]interface{}, fns map[string]any) (any, error) {
	a, err := evalNode(left, vars, fns)
	if err != nil {
		return nil, err
	}
	ab, err := boolArg(op, a)
	if err != nil {
		return nil, err
	}
	if (op == "and" && !ab) || (op == "or" && ab) {
		return ab, nil
	}
	b, err := evalNode(right, vars, fns)
	if err != nil {
		return nil, err
	}
	return boolArg(op, b)
}

func evalNode(n parse.Node, vars map[string]interface{}, fns map[string]any) (any, error) {
	switch t := n.(type) {
	case *parse.PipeNode:
		return evalPipe(t, vars, fns)
	case *parse.DotNode:
		return vars, nil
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

// lookupField walks vars by path, erroring on the first missing segment -
// text/template's own missingkey=error behaviour for dot access, as
// opposed to defined's tolerant probe.
func lookupField(vars map[string]interface{}, path []string) (any, error) {
	var current any = vars
	for i, seg := range path {
		m, ok := current.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("%s is unavailable: %s is not a mapping", strings.Join(path, "."), strings.Join(path[:i], "."))
		}
		v, ok := m[seg]
		if !ok {
			return nil, &UndefinedPathError{Path: strings.Join(path[:i+1], ".")}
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
	case *parse.ChainNode:
		return "chained field access"
	default:
		return constructName(n.Type())
	}
}
