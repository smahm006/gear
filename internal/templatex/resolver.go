package templatex

import (
	"errors"
	"fmt"

	"github.com/smahm006/gear/internal/secrets"
)

// ResolveError reports a module parameter that could not be resolved. It never
// carries the parameter's source or a rendered value. Cause is nil for a
// sensitive parameter and for failures whose text could repeat either.
type ResolveError struct {
	Module    string
	Param     string
	Sensitive bool
	Cause     error
}

func (e *ResolveError) Error() string {
	kind := "parameter"
	if e.Sensitive {
		kind = "sensitive parameter"
	}
	message := fmt.Sprintf("failed to resolve %s %q", kind, e.Param)
	if e.Module != "" {
		message = e.Module + ": " + message
	}
	if e.Cause != nil {
		message += ": " + e.Cause.Error()
	}
	return message
}

func (e *ResolveError) Unwrap() error { return e.Cause }

// Resolver resolves one module's parameters against the variables of a single
// attempt. After the first failure every method returns a zero value and does
// nothing, so a caller resolves all its fields and then checks Err once.
type Resolver struct {
	module  string
	vars    map[string]any
	secrets *secrets.Registry
	err     error
}

// NewResolver names module in diagnostics. registry receives the values that
// Secret resolves.
func NewResolver(module string, vars map[string]any, registry *secrets.Registry) *Resolver {
	return &Resolver{module: module, vars: vars, secrets: registry}
}

// Err returns the first resolution error.
func (r *Resolver) Err() error { return r.err }

// String renders text as a string.
func (r *Resolver) String(param, text string) string {
	if r.err != nil {
		return ""
	}
	out, err := Render(text, r.vars)
	if err != nil {
		r.fail(param, err)
		return ""
	}
	return out
}

// Secret renders text and registers the result before returning it.
func (r *Resolver) Secret(param, text string) string {
	if r.err != nil {
		return ""
	}
	out, err := Render(text, r.vars)
	if err != nil {
		r.err = &ResolveError{Module: r.module, Param: param, Sensitive: true}
		return ""
	}
	r.secrets.Register(out)
	return out
}

// Value resolves every string in input, which may nest lists and mappings. A
// string holding a single template action keeps the native type of its result.
// Other values are returned unchanged.
func (r *Resolver) Value(param string, input any) any {
	if r.err != nil {
		return nil
	}
	out, err := resolveValue(input, r.vars)
	if err != nil {
		r.fail(param, err)
		return nil
	}
	return out
}

// Condition evaluates a parsed condition.
func (r *Resolver) Condition(param string, condition *Condition) bool {
	if r.err != nil {
		return false
	}
	ok, err := condition.Eval(r.vars)
	if err != nil {
		r.fail(param, err)
		return false
	}
	return ok
}

// Lookup reads a dotted variable path. A missing path and a field that a skipped
// task never produced are different errors.
func (r *Resolver) Lookup(param, path string) any {
	if r.err != nil {
		return nil
	}
	value, err := Lookup(r.vars, path)
	if err != nil {
		r.fail(param, err)
		return nil
	}
	return value
}

func (r *Resolver) fail(param string, err error) {
	r.err = &ResolveError{Module: r.module, Param: param, Cause: safeCause(err)}
}

// safeCause keeps only the errors whose text names a variable or a construct.
func safeCause(err error) error {
	var (
		undefined   *UndefinedPathError
		unavailable *UnavailableSkippedFieldError
		function    *DisallowedFunctionError
		construct   *DisallowedConstructError
		boolean     *NonBooleanResultError
	)
	switch {
	case errors.As(err, &undefined):
		return undefined
	case errors.As(err, &unavailable):
		return unavailable
	case errors.As(err, &function):
		return function
	case errors.As(err, &construct):
		return construct
	case errors.As(err, &boolean):
		return errors.New("condition must evaluate to true or false")
	default:
		return nil
	}
}

// resolveValue resolves only source strings. A template result is already final.
func resolveValue(input any, vars map[string]any) (any, error) {
	switch value := input.(type) {
	case string:
		return Resolve(value, vars)
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			resolved, err := resolveValue(item, vars)
			if err != nil {
				return nil, err
			}
			out[i] = resolved
		}
		return out, nil
	case map[string]any:
		out := make(map[string]any, len(value))
		for key, item := range value {
			resolved, err := resolveValue(item, vars)
			if err != nil {
				return nil, err
			}
			out[key] = resolved
		}
		return out, nil
	default:
		return value, nil
	}
}
