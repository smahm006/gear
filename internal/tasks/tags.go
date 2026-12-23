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

// hasTag reports whether t carries name directly, or inherits it from
// any enclosing scope - its role (or pre/post section) and, walking
// innermost first, every block it is nested in (D9). A block's own
// with.tags therefore selects every descendant underneath it, the same
// way a role's tags already select every task inside it.
func (t *Task) hasTag(name string) bool {
	if t.With != nil && slices.Contains(t.With.Tags, name) {
		return true
	}
	for s := t.scope; s != nil; s = s.parent {
		if slices.Contains(s.tags, name) {
			return true
		}
	}
	return false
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

// Filter returns the tasks a playbook-wide tag expression selects,
// including descendants nested inside any block (D9). The result is a
// set rather than a list because every caller filters its own task lists
// in place - declaration order stays where it already is instead of
// being rebuilt here and discarded again. As a side effect, a block that
// keeps at least one selected child has its own Tasks pruned to that
// selected subset - "retaining parents of selected children" - so a
// descendant can select its way through an otherwise unmatched block
// without needing the whole block's own tags to match.
func (ts Tasks) Filter(tags string) (map[*Task]bool, error) {
	node, err := expression.Parse(tags)
	if err != nil {
		return nil, &TagsValidationError{Tags: tags, Err: err}
	}
	resolver := &taskResolver{tasks: ts.flatten()}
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
	pruneBlocks(ts, selected)
	return selected, nil
}

// flatten collects every task in ts, including each block's descendants
// recursively, so a tag expression can match - or name as unknown - a
// task nested arbitrarily deep.
func (ts Tasks) flatten() []*Task {
	var all []*Task
	for _, t := range ts {
		all = append(all, t)
		if t.Block != nil {
			all = append(all, t.Block.Tasks.flatten()...)
		}
	}
	return all
}

// pruneBlocks walks ts bottom-up: a nested block's own children are
// pruned first, then the block itself is kept selected once any of them
// survives, however deep the nesting - a block otherwise unmatched by
// the expression still runs, carrying only the descendants that matched.
func pruneBlocks(ts Tasks, selected map[*Task]bool) {
	for _, t := range ts {
		if t.Block == nil {
			continue
		}
		pruneBlocks(t.Block.Tasks, selected)
		kept := slices.DeleteFunc(slices.Clone(t.Block.Tasks), func(c *Task) bool { return !selected[c] })
		t.Block.Tasks = kept
		if len(kept) > 0 {
			selected[t] = true
		} else {
			delete(selected, t)
		}
	}
}
