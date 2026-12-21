// Tag selection considers the whole playbook so an expression can match
// tasks across plays and roles. The loader applies the resulting selection
// to each play in declaration order.

package tasks

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/smahm006/gear/internal/expression"
)

// TagsValidationError wraps a --tags expression error with the expression
// that produced it.
type TagsValidationError struct {
	Tags string
	Err  error
}

func (e *TagsValidationError) Error() string {
	return fmt.Sprintf("invalid tags %q\n%v", e.Tags, e.Err)
}

func (e *TagsValidationError) Unwrap() error { return e.Err }

// Task names are optional banners. Use positions for set operations so
// tasks with identical names remain distinct.
type taskResolver struct {
	tasks []*Task
}

func (t *Task) hasTag(name string) bool {
	return (t.With != nil && slices.Contains(t.With.Tags, name)) ||
		(t.scope != nil && slices.Contains(t.scope.tags, name))
}

func (r *taskResolver) Resolve(name string) (expression.Set, error) {
	var matched []string
	for i, task := range r.tasks {
		if task.hasTag(name) {
			matched = append(matched, strconv.Itoa(i))
		}
	}
	if len(matched) == 0 {
		return nil, &expression.UnknownNameError{Name: name}
	}
	return expression.NewSet(matched...), nil
}

func (r *taskResolver) All() (expression.Set, error) {
	all := make([]string, len(r.tasks))
	for i := range r.tasks {
		all[i] = strconv.Itoa(i)
	}
	return expression.NewSet(all...), nil
}

// task returns the task an evaluated id denotes, or nil if it denotes
// none. Ids are the positions taskResolver itself emitted, so only a bug
// in this file can produce one outside r.tasks.
func (r *taskResolver) task(id string) *Task {
	i, err := strconv.Atoi(id)
	if err != nil || i < 0 || i >= len(r.tasks) {
		return nil
	}
	return r.tasks[i]
}

// Filter returns the tasks a playbook-wide tag expression selects. The
// result is a set rather than a list because every caller filters its own
// task lists in place - declaration order stays where it already is
// instead of being rebuilt here and discarded again.
func (ts Tasks) Filter(tags string) (map[*Task]bool, error) {
	node, err := expression.Parse(tags)
	if err != nil {
		return nil, &TagsValidationError{Tags: tags, Err: err}
	}
	resolver := &taskResolver{tasks: ts}
	resolved, err := expression.Eval(node, resolver)
	if err != nil {
		return nil, &TagsValidationError{Tags: tags, Err: err}
	}
	selected := make(map[*Task]bool, len(resolved))
	for _, id := range resolved {
		if task := resolver.task(id); task != nil {
			selected[task] = true
		}
	}
	return selected, nil
}
