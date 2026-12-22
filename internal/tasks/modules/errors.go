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

// UndefinedItemsVariableError reports with.items naming a variable that is
// not set in the task's effective vars.
type UndefinedItemsVariableError struct {
	Name string
}

func (e *UndefinedItemsVariableError) Error() string {
	return fmt.Sprintf("items: variable %q is not defined", e.Name)
}

// InvalidItemsVariableError reports with.items naming a variable that is
// set but is not a list.
type InvalidItemsVariableError struct {
	Name string
}

func (e *InvalidItemsVariableError) Error() string {
	return fmt.Sprintf("items: variable %q is not a list", e.Name)
}

// MissingCmdError reports a shell task with no cmd - a bare !shell names
// the module but not what to run (D20).
type MissingCmdError struct{}

func (e *MissingCmdError) Error() string {
	return "shell: cmd is required"
}
