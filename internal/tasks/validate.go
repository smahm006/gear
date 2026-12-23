package tasks

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/smahm006/gear/internal/templar"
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

type taskContext int

const (
	ordinaryTask taskContext = iota
	handler
	handlerChild
)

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
				if err := templar.ValidateSyntax(name); err != nil {
					return t.invalid(err)
				}
			} else if len(subscribers(roleHandlers, playHandlers, name)) == 0 {
				return t.invalid(&UnmatchedNotifyError{Name: name})
			}
		}
		if t.With != nil {
			if err := templar.ValidateSyntax(t.With.DelegateTo); err != nil {
				return t.invalid(fmt.Errorf("with.delegate_to: %w", err))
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
