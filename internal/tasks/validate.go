package tasks

import (
	"errors"
	"fmt"
	"strings"

	"github.com/smahm006/gear/internal/templar"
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
	// that is not part of a handlers list.
	ErrSubscribeOutsideHandlers = errors.New("subscribe is only valid on a handler task")
	// ErrHandlerMissingSubscribe reports a handlers list task with no
	// subscribe to trigger it.
	ErrHandlerMissingSubscribe = errors.New("a handler task must set subscribe")
	// ErrDynamicSubscribe reports with.subscribe set to a template (D3,
	// D5) - a handler's own name must be statically known at load time,
	// since every notify resolution needs a fixed set of names to
	// validate against.
	ErrDynamicSubscribe = errors.New("subscribe must be a literal name, not a template")
	// ErrNotifyFromHandler reports and.notify set on a handler task
	// itself, directly or through a nested block - handler-to-handler
	// notification, including indirect chains, is forbidden (D3).
	ErrNotifyFromHandler = errors.New("a handler cannot itself notify")
)

// UnmatchedNotifyError reports a static and.notify with no visible
// subscriber (D5) - resolved at load time, since a literal name never
// changes per host.
type UnmatchedNotifyError struct {
	Name string
}

func (e *UnmatchedNotifyError) Error() string {
	return fmt.Sprintf("notify %q matches no visible subscriber", e.Name)
}

// isTemplated reports whether name carries a template action rather than
// being a plain literal (D3, D5) - with.subscribe only ever accepts the
// latter; and.notify accepts both, validating only a literal one against
// the visible subscriber set at load time.
func isTemplated(name string) bool {
	return strings.Contains(name, "{{")
}

// matchesSubscriber reports whether name matches a with.subscribe value
// declared in roleHandlers or playHandlers - the two handler lists
// visible from wherever the notifying task lives (D3).
func matchesSubscriber(roleHandlers, playHandlers []*Task, name string) bool {
	for _, list := range [][]*Task{roleHandlers, playHandlers} {
		for _, h := range list {
			if h.With != nil && h.With.Subscribe == name {
				return true
			}
		}
	}
	return false
}

// Validate checks every task in ts against gear's handler rules.
// handlers is true when ts is itself a handlers list - a role's
// handlers/ file, or the play's own handlers_files and inline handlers -
// false for everything else: pre, post, and a role's own tasks/ files.
// roleHandlers and playHandlers are the handler lists visible to an
// ordinary task's and.notify from this position (D3): roleHandlers is
// nil for pre/post, since only a role invocation has private handlers.
// Both are ignored when handlers is true, since a handler can never
// notify at all.
func Validate(ts []*Task, handlers bool, roleHandlers, playHandlers []*Task) error {
	for i, t := range ts {
		if t == nil {
			return &ValidationError{Name: fmt.Sprintf("#%d", i+1), Err: errors.New("expected a task mapping, got null")}
		}
		subscribed := t.With != nil && t.With.Subscribe != ""
		switch {
		case handlers && !subscribed:
			return &ValidationError{Name: t.Name, Err: ErrHandlerMissingSubscribe}
		case !handlers && subscribed:
			return &ValidationError{Name: t.Name, Err: ErrSubscribeOutsideHandlers}
		}
		if subscribed && isTemplated(t.With.Subscribe) {
			return &ValidationError{Name: t.Name, Err: ErrDynamicSubscribe}
		}
		if t.And != nil && t.And.Notify != "" {
			if handlers {
				return &ValidationError{Name: t.Name, Err: ErrNotifyFromHandler}
			}
			name := t.And.Notify
			if isTemplated(name) {
				if err := templar.ValidateSyntax(name); err != nil {
					return &ValidationError{Name: t.Name, Err: err}
				}
			} else if !matchesSubscriber(roleHandlers, playHandlers, name) {
				return &ValidationError{Name: t.Name, Err: &UnmatchedNotifyError{Name: name}}
			}
		}
		if err := validateItemsLiteral(t.items(), t.key()); err != nil {
			return &ValidationError{Name: t.Name, Err: err}
		}
		if t.Block != nil {
			if err := validateBlockSaves(t); err != nil {
				return &ValidationError{Name: t.Name, Err: err}
			}
			if err := Validate(t.Block.Tasks, handlers, roleHandlers, playHandlers); err != nil {
				return err
			}
		}
	}
	return nil
}
