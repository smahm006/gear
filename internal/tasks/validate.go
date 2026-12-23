package tasks

import (
	"errors"
	"fmt"
)

// ValidationError wraps a task-shape error with the task's name.
type ValidationError struct {
	Name string
	Err  error
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("validating task %q:\n%v", e.Name, e.Err)
}

func (e *ValidationError) Unwrap() error { return e.Err }

var (
	// ErrSubscribeOutsideHandlers reports with.subscribe set on a task
	// that is not part of a role's handlers/ file.
	ErrSubscribeOutsideHandlers = errors.New("subscribe is only valid on a handler task")
	// ErrHandlerMissingSubscribe reports a handlers/ file task with no
	// subscribe to trigger it.
	ErrHandlerMissingSubscribe = errors.New("a handler task must set subscribe")
	// ErrNotifyNotImplemented reports and.notify - handlers are deferred
	// (D11), so notify is a load-time error rather than a silent no-op.
	ErrNotifyNotImplemented = errors.New("notify: handlers are not implemented yet")
)

// Validate checks every task in ts against gear's handler rules.
// handlers is true when ts came from a role's handlers/ file, false for
// everything else - pre, post, and a role's own tasks/ files.
func Validate(ts []*Task, handlers bool) error {
	for i, t := range ts {
		if t == nil {
			return &ValidationError{Name: fmt.Sprintf("#%d", i+1), Err: errors.New("expected a task mapping, got null")}
		}
		if t.And != nil && t.And.Notify != "" {
			return &ValidationError{Name: t.Name, Err: ErrNotifyNotImplemented}
		}
		subscribed := t.With != nil && t.With.Subscribe != ""
		switch {
		case handlers && !subscribed:
			return &ValidationError{Name: t.Name, Err: ErrHandlerMissingSubscribe}
		case !handlers && subscribed:
			return &ValidationError{Name: t.Name, Err: ErrSubscribeOutsideHandlers}
		}
		if err := validateItemsLiteral(t.items(), t.key()); err != nil {
			return &ValidationError{Name: t.Name, Err: err}
		}
		if t.Block != nil {
			if err := validateBlockSaves(t); err != nil {
				return &ValidationError{Name: t.Name, Err: err}
			}
			if err := Validate(t.Block.Tasks, handlers); err != nil {
				return err
			}
		}
	}
	return nil
}
