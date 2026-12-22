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
		"lower":       Func(lowerFunc),
		"upper":       Func(upperFunc),
		"trim":        Func(trimFunc),
		"trim_start":  Func(trimStartFunc),
		"trim_end":    Func(trimEndFunc),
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

func oneStringArg(op string, args []any) (string, error) {
	v, err := oneArg(op, args)
	if err != nil {
		return "", err
	}
	return stringArg(op, v)
}

func lowerFunc(args ...any) (any, error) {
	s, err := oneStringArg("lower", args)
	if err != nil {
		return nil, err
	}
	return strings.ToLower(s), nil
}

func upperFunc(args ...any) (any, error) {
	s, err := oneStringArg("upper", args)
	if err != nil {
		return nil, err
	}
	return strings.ToUpper(s), nil
}

func trimFunc(args ...any) (any, error) {
	s, err := oneStringArg("trim", args)
	if err != nil {
		return nil, err
	}
	return strings.TrimSpace(s), nil
}

func trimStartFunc(args ...any) (any, error) {
	s, err := oneStringArg("trim_start", args)
	if err != nil {
		return nil, err
	}
	return strings.TrimLeftFunc(s, unicode.IsSpace), nil
}

func trimEndFunc(args ...any) (any, error) {
	s, err := oneStringArg("trim_end", args)
	if err != nil {
		return nil, err
	}
	return strings.TrimRightFunc(s, unicode.IsSpace), nil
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

// joinFunc takes the list first and the separator second, matching D27's
// `join .services ","` - the opposite order from replace and split, whose
// subject string leads.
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
	if !rv.IsValid() || (rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array) {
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
	switch c := v.(type) {
	case string:
		return int64(len(c)), nil
	}
	rv := reflect.ValueOf(v)
	if rv.IsValid() {
		switch rv.Kind() {
		case reflect.Slice, reflect.Array, reflect.Map:
			return int64(rv.Len()), nil
		}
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
	if !rv.IsValid() {
		return nil, &CollectionError{Op: op, Reason: fmt.Sprintf("cannot index into %T", collection)}
	}
	switch rv.Kind() {
	case reflect.Map:
		k, ok := key.(string)
		if !ok {
			return nil, &CollectionError{Op: op, Reason: fmt.Sprintf("map key must be a string, got %T", key)}
		}
		v := rv.MapIndex(reflect.ValueOf(k))
		if !v.IsValid() {
			return nil, &CollectionError{Op: op, Reason: fmt.Sprintf("key %q not found", k)}
		}
		return v.Interface(), nil
	case reflect.Slice, reflect.Array:
		op2, ok := toOperand(key)
		if !ok || !op2.isInt {
			return nil, &CollectionError{Op: op, Reason: fmt.Sprintf("list index must be an integer, got %T", key)}
		}
		i := op2.i
		if i < 0 || i >= int64(rv.Len()) {
			return nil, &CollectionError{Op: op, Reason: fmt.Sprintf("index %d out of range for list of length %d", i, rv.Len())}
		}
		return rv.Index(int(i)).Interface(), nil
	default:
		return nil, &CollectionError{Op: op, Reason: fmt.Sprintf("cannot index into %T", collection)}
	}
}
