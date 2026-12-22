package templar

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"text/template/parse"
)

// Func is the signature every whitelisted helper implements: Resolve's
// native evaluator calls it directly, with no stringify-and-reparse step.
type Func func(args ...any) (any, error)

// functionNames validates identifiers at parse time - passed to the raw
// text/template/parse package, which otherwise recognises no function,
// not even genuine text/template builtins (those are merged in later by
// the full template package). ParseCondition uses this directly so a
// condition is bounded to exactly this set even though its eventual
// execution runs on the full template engine.
var functionNames = map[string]any{
	"eq": true, "ne": true, "lt": true, "le": true, "gt": true, "ge": true,
	"and": true, "or": true, "not": true,
	"defined": true, "contains": true,
	"int": true, "float": true, "bool": true, "string": true,
	"add": true, "sub": true, "mul": true, "div": true, "mod": true,
	"min": true, "max": true, "ceil": true, "floor": true, "round": true,
	"lower": true, "upper": true, "trim": true, "trim_start": true, "trim_end": true,
	"starts_with": true, "ends_with": true, "replace": true, "split": true, "join": true,
	"len": true, "index": true,
}

// templateFuncs returns the two helpers that are not genuine text/template
// builtins, bound to vars. Render, Condition.Eval and Resolve's shape probe
// all execute on the real template engine, which already supplies
// eq/ne/lt/le/gt/ge/and/or/not as builtins - including and/or's
// short-circuit evaluation, which is only applied when the engine resolves
// the name to its own builtin rather than a FuncMap override, so those
// three must never be added here.
func templateFuncs(vars map[string]interface{}) map[string]any {
	fns := map[string]any{
		"defined":  Func(definedFunc(vars)),
		"contains": Func(containsFuncVariadic),
	}
	for name, fn := range numericFuncs() {
		fns[name] = fn
	}
	for name, fn := range collectionFuncs() {
		fns[name] = fn
	}
	return fns
}

// resolveFuncs returns the full whitelist for Resolve's native evaluator,
// which never runs on the template engine and so must implement
// eq/ne/lt/le/gt/ge/and/or/not itself rather than relying on its builtins.
// and/or are still dispatched through evalShortCircuit for laziness; their
// entries here only satisfy the identifier-exists check in evalCommand.
func resolveFuncs(vars map[string]interface{}) map[string]any {
	fns := map[string]any{
		"eq": Func(eqFunc), "ne": Func(neFunc),
		"lt": Func(ltFunc), "le": Func(leFunc), "gt": Func(gtFunc), "ge": Func(geFunc),
		"and": Func(andFunc), "or": Func(orFunc), "not": Func(notFunc),
		"defined":  Func(definedFunc(vars)),
		"contains": Func(containsFuncVariadic),
	}
	for name, fn := range numericFuncs() {
		fns[name] = fn
	}
	for name, fn := range collectionFuncs() {
		fns[name] = fn
	}
	return fns
}

// IncompatibleComparisonError reports an eq/ne/lt/le/gt/ge call whose
// operands have no defined ordering or equality relationship to each other.
type IncompatibleComparisonError struct {
	A, B any
}

func (e *IncompatibleComparisonError) Error() string {
	return fmt.Sprintf("cannot compare %T and %T", e.A, e.B)
}

func classifyNumeric(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int8:
		return float64(n), true
	case int16:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint8:
		return float64(n), true
	case uint16:
		return float64(n), true
	case uint32:
		return float64(n), true
	case uint64:
		return float64(n), true
	case float32:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

func equalValues(a, b any) (bool, error) {
	if a == nil || b == nil {
		return a == nil && b == nil, nil
	}
	if af, ok := classifyNumeric(a); ok {
		bf, ok := classifyNumeric(b)
		if !ok {
			return false, &IncompatibleComparisonError{A: a, B: b}
		}
		return af == bf, nil
	}
	if as, ok := a.(string); ok {
		bs, ok := b.(string)
		if !ok {
			return false, &IncompatibleComparisonError{A: a, B: b}
		}
		return as == bs, nil
	}
	if ab, ok := a.(bool); ok {
		bb, ok := b.(bool)
		if !ok {
			return false, &IncompatibleComparisonError{A: a, B: b}
		}
		return ab == bb, nil
	}
	return reflect.DeepEqual(a, b), nil
}

func orderValues(a, b any) (int, error) {
	if af, ok := classifyNumeric(a); ok {
		bf, ok := classifyNumeric(b)
		if !ok {
			return 0, &IncompatibleComparisonError{A: a, B: b}
		}
		switch {
		case af < bf:
			return -1, nil
		case af > bf:
			return 1, nil
		default:
			return 0, nil
		}
	}
	if as, ok := a.(string); ok {
		bs, ok := b.(string)
		if !ok {
			return 0, &IncompatibleComparisonError{A: a, B: b}
		}
		return strings.Compare(as, bs), nil
	}
	return 0, &IncompatibleComparisonError{A: a, B: b}
}

func eqFunc(args ...any) (any, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("eq requires two arguments, got %d", len(args))
	}
	return equalValues(args[0], args[1])
}

func neFunc(args ...any) (any, error) {
	v, err := eqFunc(args...)
	if err != nil {
		return nil, err
	}
	return !v.(bool), nil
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

var (
	ltFunc = compareFunc("lt", func(c int) bool { return c < 0 })
	leFunc = compareFunc("le", func(c int) bool { return c <= 0 })
	gtFunc = compareFunc("gt", func(c int) bool { return c > 0 })
	geFunc = compareFunc("ge", func(c int) bool { return c >= 0 })
)

func boolArg(name string, v any) (bool, error) {
	b, ok := v.(bool)
	if !ok {
		return false, fmt.Errorf("%s requires a boolean argument, got %T", name, v)
	}
	return b, nil
}

func andFunc(args ...any) (any, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("and requires two arguments, got %d", len(args))
	}
	a, err := boolArg("and", args[0])
	if err != nil {
		return nil, err
	}
	if !a {
		return false, nil
	}
	return boolArg("and", args[1])
}

func orFunc(args ...any) (any, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("or requires two arguments, got %d", len(args))
	}
	a, err := boolArg("or", args[0])
	if err != nil {
		return nil, err
	}
	if a {
		return true, nil
	}
	return boolArg("or", args[1])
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
		_, found := lookup(vars, path)
		return found, nil
	}
}

// lookup walks root by path's dotted segments, distinguishing a missing
// segment from a present value that happens to be nil - both are
// reported as found=false, since a type mismatch mid-path (indexing into
// a scalar) is also absence from defined's point of view.
func lookup(root any, path string) (value any, found bool) {
	current := root
	for _, seg := range strings.Split(path, ".") {
		m, ok := current.(map[string]interface{})
		if !ok {
			return nil, false
		}
		v, ok := m[seg]
		if !ok {
			return nil, false
		}
		current = v
	}
	return current, true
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

func containsFuncVariadic(args ...any) (any, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("contains requires two arguments, got %d", len(args))
	}
	return containsFunc(args[0], args[1]), nil
}

// controlKeyword matches a condition that opens with a block action gear
// does not support. Those actions need a matching {{end}}, which a
// single-action condition can never supply, so text/template's own error for
// them ("unexpected EOF") never names the keyword the author actually wrote.
var controlKeyword = regexp.MustCompile(`^\s*(if|range|with|define)\b`)

// notDefined extracts the function name from text/template's own
// `function "x" not defined` parse error - how it reports any identifier
// absent from the funcs map passed to parse.Parse, which is exactly the
// signal a disallowed function (call, printf, len, ...) produces here.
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
