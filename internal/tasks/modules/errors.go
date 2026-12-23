package modules

import "fmt"

// UnsupportedVerdictError reports a Create/Modify/Remove call on a module
// whose Query never returns the matching verdict - reachable only if the
// engine's dispatch has a bug, since the module itself never decides to
// act.
type UnsupportedVerdictError struct {
	Module string
	Method string
}

func (e *UnsupportedVerdictError) Error() string {
	return fmt.Sprintf("module %q: %s not supported", e.Module, e.Method)
}

// InvalidItemsSourceError reports an unsupported loop source.
type InvalidItemsSourceError struct{}

func (e *InvalidItemsSourceError) Error() string {
	return "items: must be a list, a mapping or a variable name"
}

// MissingCmdError reports a shell task without a command.
type MissingCmdError struct{}

func (e *MissingCmdError) Error() string {
	return "shell: cmd is required"
}
