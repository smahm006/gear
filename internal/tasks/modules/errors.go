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

// InvalidItemsSourceError reports with.items decoding to something that
// can never be a loop source - a number, a boolean, an explicit null
// (D15). A variable name that turns out to resolve to the wrong shape at
// run time is a separate, task-level error, since only package tasks ever
// sees the resolved value.
type InvalidItemsSourceError struct{}

func (e *InvalidItemsSourceError) Error() string {
	return "items: must be a list, a mapping or a variable name"
}

// MissingCmdError reports a shell task with no cmd - a bare !shell names
// the module but not what to run (D20).
type MissingCmdError struct{}

func (e *MissingCmdError) Error() string {
	return "shell: cmd is required"
}
