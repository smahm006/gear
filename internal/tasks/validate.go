package tasks

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/templatex"
)

// ValidationError wraps a task-shape error with the task's name.
type ValidationError struct {
	Name         string
	Line, Column int
	// Blocks names the enclosing blocks, outermost first.
	Blocks []string
	Err    error
}

func (e *ValidationError) Error() string {
	var b strings.Builder
	if e.Line != 0 {
		fmt.Fprintf(&b, "%d:%d: ", e.Line, e.Column)
	}
	fmt.Fprintf(&b, "validating task %q", e.Name)
	for _, block := range slices.Backward(e.Blocks) {
		fmt.Fprintf(&b, " in block %q", block)
	}
	fmt.Fprintf(&b, ": %v", e.Err)
	return b.String()
}

func (t *Task) invalid(err error) error {
	return &ValidationError{Name: t.Name, Line: t.line, Column: t.column, Err: err}
}

func (e *ValidationError) Unwrap() error { return e.Err }

var (
	// ErrSubscribeOutsideHandlers reports with.subscribe set on a task
	// that is not part of a handlers list.
	ErrSubscribeOutsideHandlers = errors.New("subscribe is only valid on a handler task")
	// ErrHandlerMissingSubscribe reports a handlers list task with no
	// subscribe to trigger it.
	ErrHandlerMissingSubscribe = errors.New("a handler task must set subscribe")
	// ErrDynamicSubscribe reports a templated subscription. Subscriber names must
	// be known at load time.
	ErrDynamicSubscribe = errors.New("subscribe must be a literal name, not a template")
	// ErrCaptureNotAllowed reports output.capture on a module that runs no
	// user command.
	ErrCaptureNotAllowed = errors.New("output.capture is only valid on a shell task or a block")
	// ErrNotifyFromHandler reports a notification inside a handler, including
	// nested tasks.
	ErrNotifyFromHandler = errors.New("a handler cannot itself notify")
)

// UnmatchedNotifyError reports a literal notification without a visible subscriber.
type UnmatchedNotifyError struct {
	Name string
}

func (e *UnmatchedNotifyError) Error() string {
	return fmt.Sprintf("notify %q matches no visible subscriber", e.Name)
}

// isTemplated detects template actions in a notification name.
func isTemplated(name string) bool {
	return strings.Contains(name, "{{")
}

type taskContext int

const (
	ordinaryTask taskContext = iota
	handler
	handlerChild
)

// Validate checks ordinary notifications against visible subscribers. Handler lists
// require subscriptions and cannot notify.
func Validate(ts []*Task, handlers bool, roleHandlers, playHandlers []*Task) error {
	kind := ordinaryTask
	if handlers {
		kind = handler
	}
	return validateList(ts, kind, roleHandlers, playHandlers)
}

func validateList(ts Tasks, kind taskContext, roleHandlers, playHandlers Tasks) error {
	for i, t := range ts {
		if t == nil {
			return &ValidationError{Name: fmt.Sprintf("#%d", i+1), Err: errors.New("expected a task mapping, got null")}
		}
		subscribed := t.With != nil && t.With.Subscribe != ""
		switch {
		case kind == handler && !subscribed:
			return t.invalid(ErrHandlerMissingSubscribe)
		case kind != handler && subscribed:
			return t.invalid(ErrSubscribeOutsideHandlers)
		}
		if subscribed && isTemplated(t.With.Subscribe) {
			return t.invalid(ErrDynamicSubscribe)
		}
		if name := t.notify(); name != "" {
			if kind != ordinaryTask {
				return t.invalid(ErrNotifyFromHandler)
			}

			if isTemplated(name) {
				if err := templatex.ValidateSyntax(name); err != nil {
					return t.invalid(err)
				}
			} else if len(subscribers(roleHandlers, playHandlers, name)) == 0 {
				return t.invalid(&UnmatchedNotifyError{Name: name})
			}
		}
		if t.With != nil {
			if err := templatex.ValidateSyntax(t.With.DelegateTo); err != nil {
				return t.invalid(fmt.Errorf("with.delegate_to: %w", err))
			}
		}
		if _, set := t.ownCapture(); set && t.Block == nil {
			if _, shell := t.Module.(*modules.Shell); !shell {
				return t.invalid(ErrCaptureNotAllowed)
			}
		}
		if err := validateItemsLiteral(t.items(), t.key()); err != nil {
			return t.invalid(err)
		}
		if t.Block != nil {
			child_kind := ordinaryTask
			if kind != ordinaryTask {
				child_kind = handlerChild
			}
			if err := validateList(t.Block.Tasks, child_kind, roleHandlers, playHandlers); err != nil {
				var invalid *ValidationError
				if errors.As(err, &invalid) {
					invalid.Blocks = append([]string{t.Name}, invalid.Blocks...)
				}
				return err
			}
			if err := validateBlockSaves(t); err != nil {
				return t.invalid(err)
			}
		}
	}
	return nil
}
