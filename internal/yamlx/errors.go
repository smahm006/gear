package yamlx

import (
	"errors"
	"fmt"
	"strings"

	yaml "go.yaml.in/yaml/v4"
)

// Error is a single positioned YAML error: the file it came from, its line
// and column, and the offending source line rendered with a caret. Gear's
// own semantic errors (an unknown module tag, a malformed condition) use
// this same type via NewError, so a typo reads identically whether the
// library or gear caught it.
type Error struct {
	Path   string
	Line   int
	Column int
	Source string
	Msg    string
}

func (e *Error) Error() string {
	var b strings.Builder
	if e.Path != "" {
		fmt.Fprintf(&b, "%s:%d:%d: %s", e.Path, e.Line, e.Column, e.Msg)
	} else {
		fmt.Fprintf(&b, "%d:%d: %s", e.Line, e.Column, e.Msg)
	}
	if e.Source != "" {
		col := max(e.Column, 1)
		fmt.Fprintf(&b, "\n%s\n%s^", e.Source, strings.Repeat(" ", col-1))
	}
	return b.String()
}

// Errors is more than one positioned error from a single decode.
type Errors []*Error

func (es Errors) Error() string {
	msgs := make([]string, len(es))
	for i, e := range es {
		msgs[i] = e.Error()
	}
	return strings.Join(msgs, "\n\n")
}

// NewError builds an Error positioned at node's line and column, for gear's
// own validation errors raised while walking a decoded Node. Like Decode,
// it runs inside a custom UnmarshalYAML with no path or source bytes of its
// own; the outer Unmarshal fills both in.
func NewError(node *Node, msg string) *Error {
	return newError("", nil, node.Line, node.Column, msg)
}

func newError(path string, data []byte, line, column int, msg string) *Error {
	return &Error{
		Path:   path,
		Line:   line,
		Column: column,
		Source: sourceLine(data, line),
		Msg:    msg,
	}
}

func sourceLine(data []byte, line int) string {
	if line < 1 {
		return ""
	}
	lines := strings.Split(string(data), "\n")
	if line > len(lines) {
		return ""
	}
	return lines[line-1]
}

// wrap turns an error returned by the underlying library into *Error or
// Errors, positioned against path and data.
func wrap(path string, data []byte, err error) error {
	var many *yaml.LoadErrors
	var one *yaml.LoadError
	var out Errors
	switch {
	case errors.As(err, &many):
		for _, le := range many.Errors {
			out = append(out, flattenLoadError(path, data, le)...)
		}
	case errors.As(err, &one):
		out = flattenLoadError(path, data, one)
	default:
		return &Error{Path: path, Msg: err.Error()}
	}
	if len(out) == 1 {
		return out[0]
	}
	return out
}

// flattenLoadError unwraps a library LoadError down to the *Error or Errors
// raised by a nested custom UnmarshalYAML (built via Decode with no path or
// data of its own), filling in path and source from the outer call. This
// keeps the reported position the innermost one - where the bad key
// actually is - rather than the position of the enclosing node.
func flattenLoadError(path string, data []byte, le *yaml.LoadError) []*Error {
	if cause := le.Unwrap(); cause != nil {
		var nested *Error
		if errors.As(cause, &nested) {
			return []*Error{fillPosition(path, data, nested)}
		}
		var nestedMulti Errors
		if errors.As(cause, &nestedMulti) {
			filled := make([]*Error, len(nestedMulti))
			for i, n := range nestedMulti {
				filled[i] = fillPosition(path, data, n)
			}
			return filled
		}
	}
	return []*Error{newError(path, data, le.Mark.Line, le.Mark.Column, le.Message)}
}

func fillPosition(path string, data []byte, e *Error) *Error {
	if e.Path == "" {
		e.Path = path
	}
	if e.Source == "" {
		e.Source = sourceLine(data, e.Line)
	}
	return e
}
