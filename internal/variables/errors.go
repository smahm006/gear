package variables

import "fmt"

// ExtraVarsError wraps a malformed --extra-vars entry.
type ExtraVarsError struct {
	Entry string
}

func (e *ExtraVarsError) Error() string {
	return fmt.Sprintf("invalid --extra-vars %q: want key=value", e.Entry)
}

// VarsFileError identifies the play and variable file that failed to load.
type VarsFileError struct {
	Path string
	Err  error
}

func (e *VarsFileError) Error() string {
	return fmt.Sprintf("loading vars_files %q: %v", e.Path, e.Err)
}

func (e *VarsFileError) Unwrap() error { return e.Err }
