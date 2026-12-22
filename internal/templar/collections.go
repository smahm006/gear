package templar

import (
	"fmt"
	"reflect"
	"strings"
	"unicode"
)

// CollectionError reports a string or collection helper call whose argument
// count, argument type, list index or map key cannot satisfy the call -
// contextual detail for an invalid index, a missing key or an incompatible
// type (D27).
type CollectionError struct {
	Op     string
	Reason string
}

func (e *CollectionError) Error() string {
	return fmt.Sprintf("%s: %s", e.Op, e.Reason)
}

func collectionFuncs() map[string]any {
	return map[string]any{
		"contains":    Func(containsFunc),
		"lower":       transform("lower", strings.ToLower),
		"upper":       transform("upper", strings.ToUpper),
		"trim":        transform("trim", strings.TrimSpace),
		"trim_start":  transform("trim_start", func(s string) string { return strings.TrimLeftFunc(s, unicode.IsSpace) }),
		"trim_end":    transform("trim_end", func(s string) string { return strings.TrimRightFunc(s, unicode.IsSpace) }),
		"starts_with": Func(startsWithFunc),
		"ends_with":   Func(endsWithFunc),
		"replace":     Func(replaceFunc),
		"split":       Func(splitFunc),
		"join":        Func(joinFunc),
		"len":         Func(lenFunc),
		"index":       Func(indexFunc),
	}
}

func stringArg(op string, v any) (string, error) {
	s, ok := v.(string)
	if !ok {
		return "", &CollectionError{Op: op, Reason: fmt.Sprintf("requires a string argument, got %T", v)}
	}
	return s, nil
}

func twoStringArgs(op string, args []any) (string, string, error) {
	if len(args) != 2 {
		return "", "", &CollectionError{Op: op, Reason: fmt.Sprintf("requires two arguments, got %d", len(args))}
	}
	a, err := stringArg(op, args[0])
	if err != nil {
		return "", "", err
	}
	b, err := stringArg(op, args[1])
	if err != nil {
		return "", "", err
	}
	return a, b, nil
}

func transform(op string, fn func(string) string) Func {
	return func(args ...any) (any, error) {
		v, err := oneArg(op, args)
		if err != nil {
			return nil, err
		}
		s, err := stringArg(op, v)
		if err != nil {
			return nil, err
		}
		return fn(s), nil
	}
}

func startsWithFunc(args ...any) (any, error) {
	s, prefix, err := twoStringArgs("starts_with", args)
	if err != nil {
		return nil, err
	}
	return strings.HasPrefix(s, prefix), nil
}

func endsWithFunc(args ...any) (any, error) {
	s, suffix, err := twoStringArgs("ends_with", args)
	if err != nil {
		return nil, err
	}
	return strings.HasSuffix(s, suffix), nil
}

// replaceFunc mirrors the D27 argument order: the subject string comes
// first, then the substring to replace, then its replacement.
func replaceFunc(args ...any) (any, error) {
	const op = "replace"
	if len(args) != 3 {
		return nil, &CollectionError{Op: op, Reason: fmt.Sprintf("requires three arguments, got %d", len(args))}
	}
	s, err := stringArg(op, args[0])
	if err != nil {
		return nil, err
	}
	old, err := stringArg(op, args[1])
	if err != nil {
		return nil, err
	}
	replacement, err := stringArg(op, args[2])
	if err != nil {
		return nil, err
	}
	return strings.ReplaceAll(s, old, replacement), nil
}

func splitFunc(args ...any) (any, error) {
	s, sep, err := twoStringArgs("split", args)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(s, sep)
	out := make([]interface{}, len(parts))
	for i, p := range parts {
		out[i] = p
	}
	return out, nil
}

func joinFunc(args ...any) (any, error) {
	const op = "join"
	if len(args) != 2 {
		return nil, &CollectionError{Op: op, Reason: fmt.Sprintf("requires two arguments, got %d", len(args))}
	}
	parts, err := stringSlice(op, args[0])
	if err != nil {
		return nil, err
	}
	sep, err := stringArg(op, args[1])
	if err != nil {
		return nil, err
	}
	return strings.Join(parts, sep), nil
}

func stringSlice(op string, v any) ([]string, error) {
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil, &CollectionError{Op: op, Reason: fmt.Sprintf("requires a list, got %T", v)}
	}
	out := make([]string, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		s, ok := rv.Index(i).Interface().(string)
		if !ok {
			return nil, &CollectionError{Op: op, Reason: fmt.Sprintf("element %d is not a string, got %T", i, rv.Index(i).Interface())}
		}
		out[i] = s
	}
	return out, nil
}

// lenFunc reports the length of a string, list or map (D27). Any other
// argument type, including a number or bool, is rejected rather than
// coerced.
func lenFunc(args ...any) (any, error) {
	const op = "len"
	v, err := oneArg(op, args)
	if err != nil {
		return nil, err
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.String, reflect.Slice, reflect.Array, reflect.Map:
		return int64(rv.Len()), nil
	}
	return nil, &CollectionError{Op: op, Reason: fmt.Sprintf("cannot measure length of %T", v)}
}

// indexFunc walks collection by one or more keys (D27's "indexed field
// traversal"): a string key looks up a map entry, including a punctuation
// key a FieldNode path cannot express, and an integer key looks up a
// zero-based list element. A missing key, an out-of-range index or a key of
// the wrong kind for the collection in hand fails with context rather than
// returning a zero value.
func indexFunc(args ...any) (any, error) {
	const op = "index"
	if len(args) < 2 {
		return nil, &CollectionError{Op: op, Reason: fmt.Sprintf("requires a collection and at least one key, got %d arguments", len(args))}
	}
	current := args[0]
	for _, key := range args[1:] {
		v, err := indexOnce(current, key)
		if err != nil {
			return nil, err
		}
		current = v
	}
	return current, nil
}

func indexOnce(collection, key any) (any, error) {
	const op = "index"
	rv := reflect.ValueOf(collection)
	switch rv.Kind() {
	case reflect.Map:
		k, ok := key.(string)
		if !ok {
			return nil, &CollectionError{Op: op, Reason: fmt.Sprintf("map key must be a string, got %T", key)}
		}
		if !reflect.TypeOf(k).AssignableTo(rv.Type().Key()) {
			return nil, &CollectionError{Op: op, Reason: fmt.Sprintf("string key cannot index %T", collection)}
		}
		v := rv.MapIndex(reflect.ValueOf(k))
		if !v.IsValid() {
			return nil, &CollectionError{Op: op, Reason: fmt.Sprintf("key %q not found", k)}
		}
		return v.Interface(), nil
	case reflect.Slice, reflect.Array:
		index, ok := toOperand(key)
		if !ok || !index.isInt {
			return nil, &CollectionError{Op: op, Reason: fmt.Sprintf("list index must be an integer, got %T", key)}
		}
		i := index.i
		if i < 0 || i >= int64(rv.Len()) {
			return nil, &CollectionError{Op: op, Reason: fmt.Sprintf("index %d out of range for list of length %d", i, rv.Len())}
		}
		return rv.Index(int(i)).Interface(), nil
	default:
		return nil, &CollectionError{Op: op, Reason: fmt.Sprintf("cannot index into %T", collection)}
	}
}

func containsFunc(args ...any) (any, error) {
	if len(args) != 2 {
		return nil, &CollectionError{Op: "contains", Reason: fmt.Sprintf("requires two arguments, got %d", len(args))}
	}
	haystack, needle := args[0], args[1]
	if s, ok := haystack.(string); ok {
		n, err := stringArg("contains", needle)
		if err != nil {
			return nil, err
		}
		return strings.Contains(s, n), nil
	}
	v := reflect.ValueOf(haystack)
	switch v.Kind() {
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			// Heterogeneous lists can contain unrelated types.
			if equal, _ := equalValues(v.Index(i).Interface(), needle); equal {
				return true, nil
			}
		}
	case reflect.Map:
		for _, key := range v.MapKeys() {
			if reflect.DeepEqual(key.Interface(), needle) {
				return true, nil
			}
		}
	default:
		return nil, &CollectionError{Op: "contains", Reason: fmt.Sprintf("cannot search %T", haystack)}
	}
	return false, nil
}
