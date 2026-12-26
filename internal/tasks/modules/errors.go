package modules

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
