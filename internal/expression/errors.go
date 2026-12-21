package expression

import "fmt"

// SyntaxError reports a malformed expression: an unexpected token, a missing
// closing paren, or trailing input after a complete expression.
type SyntaxError struct {
	Expr string
	Pos  int
	Msg  string
}

func (e *SyntaxError) Error() string {
	return fmt.Sprintf("%s\nat position %d: %s", e.Expr, e.Pos, e.Msg)
}

// UnknownNameError reports a leaf identifier the resolver has never heard of
// under any name it knows - a typo, as opposed to a name that is valid but
// happens to match nothing in the current context.
type UnknownNameError struct {
	Name string
}

func (e *UnknownNameError) Error() string {
	return fmt.Sprintf("unknown name %q", e.Name)
}
