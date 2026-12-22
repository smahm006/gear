package templar

import (
	"cmp"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"strings"
	"text/template/parse"
)

// Func is the signature every whitelisted helper implements: Resolve's
// native evaluator calls it directly, with no stringify-and-reparse step.
type Func func(args ...any) (any, error)

// The raw parser recognises only these names. Keep and/or as real
// builtins in text/template so it can short-circuit guarded accesses.
var helpers = func() map[string]any {
	fns := numericFuncs()
	maps.Copy(fns, collectionFuncs())
	maps.Copy(fns, map[string]any{
		"eq": Func(eqFunc), "ne": Func(neFunc), "not": Func(notFunc),
		"lt": compareFunc("lt", func(c int) bool { return c < 0 }),
		"le": compareFunc("le", func(c int) bool { return c <= 0 }),
		"gt": compareFunc("gt", func(c int) bool { return c > 0 }),
		"ge": compareFunc("ge", func(c int) bool { return c >= 0 }),
	})
	return fns
}()

// These operations need the current host or unevaluated arguments.
var specialForms = map[string]any{"defined": true, "and": true, "or": true}

// IncompatibleComparisonError reports an eq/ne/lt/le/gt/ge call whose
// operands have no defined ordering or equality relationship to each other.
type IncompatibleComparisonError struct {
	A, B any
}

func (e *IncompatibleComparisonError) Error() string {
	return fmt.Sprintf("cannot compare %T and %T", e.A, e.B)
}

func compareNumbers(a, b operand) int {
	if a.isInt && b.isInt {
		return cmp.Compare(a.i, b.i)
	}
	return cmp.Compare(a.asFloat(), b.asFloat())
}

func equalValues(a, b any) (bool, error) {
	if a == nil || b == nil {
		return a == nil && b == nil, nil
	}
	if left, ok := toOperand(a); ok {
		if right, ok := toOperand(b); ok {
			return compareNumbers(left, right) == 0, nil
		}
	}
	if reflect.TypeOf(a) != reflect.TypeOf(b) {
		return false, &IncompatibleComparisonError{A: a, B: b}
	}
	return reflect.DeepEqual(a, b), nil
}

func orderValues(a, b any) (int, error) {
	if left, ok := toOperand(a); ok {
		if right, ok := toOperand(b); ok {
			return compareNumbers(left, right), nil
		}
	}
	if left, ok := a.(string); ok {
		if right, ok := b.(string); ok {
			return strings.Compare(left, right), nil
		}
	}
	return 0, &IncompatibleComparisonError{A: a, B: b}
}

func eqFunc(args ...any) (any, error) {
	if len(args) < 2 {
		return nil, fmt.Errorf("eq requires at least two arguments, got %d", len(args))
	}
	for _, value := range args[1:] {
		equal, err := equalValues(args[0], value)
		if err != nil || equal {
			return equal, err
		}
	}
	return false, nil
}

func neFunc(args ...any) (any, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("ne requires two arguments, got %d", len(args))
	}
	equal, err := equalValues(args[0], args[1])
	return !equal, err
}

func compareFunc(name string, want func(int) bool) Func {
	return func(args ...any) (any, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("%s requires two arguments, got %d", name, len(args))
		}
		c, err := orderValues(args[0], args[1])
		if err != nil {
			return nil, err
		}
		return want(c), nil
	}
}

func boolArg(name string, v any) (bool, error) {
	b, ok := v.(bool)
	if !ok {
		return false, fmt.Errorf("%s requires a boolean argument, got %T", name, v)
	}
	return b, nil
}

func notFunc(args ...any) (any, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("not requires one argument, got %d", len(args))
	}
	b, err := boolArg("not", args[0])
	if err != nil {
		return nil, err
	}
	return !b, nil
}

// definedFunc reports whether path is present in vars: every dotted
// segment resolves to a key in a nested mapping. A missing segment, or a
// segment that would require indexing into a non-mapping value, is not
// defined. Explicit null, false, zero and empty string are present (D27).
func definedFunc(vars map[string]interface{}) Func {
	return func(args ...any) (any, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("defined requires one argument, got %d", len(args))
		}
		path, ok := args[0].(string)
		if !ok {
			return nil, fmt.Errorf("defined requires a string path, got %T", args[0])
		}
		_, err := lookupField(vars, strings.Split(path, "."))
		return err == nil, nil
	}
}

// controlKeyword matches a condition that opens with a block action gear
// does not support. Those actions need a matching {{end}}, which a
// single-action condition can never supply, so text/template's own error for
// them ("unexpected EOF") never names the keyword the author actually wrote.
var controlKeyword = regexp.MustCompile(`^\s*(if|range|with|define)\b`)

// notDefined extracts the function name from text/template's own
// `function "x" not defined` parse error - how it reports any identifier
// absent from the funcs map passed to parse.Parse, which is exactly the
// signal a disallowed function (call, printf, slice, ...) produces here.
var notDefined = regexp.MustCompile(`function "([^"]+)" not defined`)

// constructName names the top-level node type of a parsed condition, for an
// error that tells the author which construct they used.
func constructName(t parse.NodeType) string {
	switch t {
	case parse.NodeIf:
		return "if"
	case parse.NodeRange:
		return "range"
	case parse.NodeWith:
		return "with"
	case parse.NodeTemplate:
		return "template"
	case parse.NodeText:
		return "text outside a single action"
	default:
		return "that construct"
	}
}
