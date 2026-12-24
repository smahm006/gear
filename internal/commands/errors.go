package commands

import "fmt"

// InvalidEnvKeyError reports an environment variable name that cannot be
// written as a bare K=V assignment word, so quoting it would not help -
// the key itself must be rejected.
type InvalidEnvKeyError struct {
	Key string
}

func (e *InvalidEnvKeyError) Error() string {
	return fmt.Sprintf("invalid environment variable name %q", e.Key)
}

// UnsafeCommandError reports a shell metacharacter found outside single
// quotes in a built command. Every builder quotes its interpolated values
// before returning, so this signals a bug in this package rather than
// anything a caller did.
type UnsafeCommandError struct {
	Command string
	Char    rune
}

func (e *UnsafeCommandError) Error() string {
	return fmt.Sprintf("unsafe command %q: unquoted metacharacter %q", e.Command, e.Char)
}
