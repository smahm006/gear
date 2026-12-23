// items.go implements D15: with.items and with.key are resolved once per
// host at task entry, against that host's current variables - including
// values saved by earlier tasks - never against a single play-wide list,
// since two hosts can see different previous results and therefore
// different collections entirely. A fully literal source needs no host
// at all and is validated the same way at load time, with vars nil.

package tasks

import (
	"errors"
	"fmt"
	"sort"
	"strconv"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/templar"
)

// UndefinedItemsVariableError reports with.items naming a variable that is
// not set in the task's effective vars.
type UndefinedItemsVariableError struct {
	Name string
}

func (e *UndefinedItemsVariableError) Error() string {
	return fmt.Sprintf("items: variable %q is not defined", e.Name)
}

// InvalidItemsVariableError reports with.items naming a variable that
// resolves to something other than a list or a mapping (D15).
type InvalidItemsVariableError struct {
	Name string
}

func (e *InvalidItemsVariableError) Error() string {
	return fmt.Sprintf("items: variable %q does not resolve to a list or a mapping", e.Name)
}

// RedundantKeySelectorError reports with.key set alongside a direct
// dictionary source, which is already keyed by its own entries (D15).
type RedundantKeySelectorError struct{}

func (e *RedundantKeySelectorError) Error() string {
	return "key: redundant on a direct dictionary, already keyed by its own entries"
}

// MissingKeyFieldError reports with.key naming a field absent from one of
// the loop's items.
type MissingKeyFieldError struct {
	Key string
}

func (e *MissingKeyFieldError) Error() string {
	return fmt.Sprintf("key: item has no field %q", e.Key)
}

// NullKeyError reports a selected key whose value is explicitly null -
// never a valid canonical key (D15).
type NullKeyError struct {
	Key string
}

func (e *NullKeyError) Error() string {
	return fmt.Sprintf("key: %q is null", e.Key)
}

// CompositeKeyError reports a selected key whose value is a list or a
// mapping - never a valid canonical key (D15).
type CompositeKeyError struct {
	Key string
}

func (e *CompositeKeyError) Error() string {
	return fmt.Sprintf("key: %q is not a scalar", e.Key)
}

// DuplicateItemKeyError reports two loop iterations resolving to the same
// canonical key - never silently overwritten (D15).
type DuplicateItemKeyError struct {
	Key string
}

func (e *DuplicateItemKeyError) Error() string {
	return fmt.Sprintf("items: duplicate key %q", e.Key)
}

// loop reports whether t iterates with.items at all - an entirely
// omitted with.items means an ordinary, non-looping task that runs once
// (D15), distinct from an explicit, possibly empty, source.
func (t *Task) loop() bool {
	return t.items() != nil
}

// key resolves t.With.Key, nil-safe for a task with no with: at all.
func (t *Task) key() string {
	if t.With == nil {
		return ""
	}
	return t.With.Key
}

// resolveItems implements D15 for one host at task entry: t's source -
// an inline list, an inline direct dictionary, or a variable (bare or
// dotted) resolving to one of those shapes - snapshotted once against
// vars. keyed reports whether the loop selected a key, automatically for
// a dictionary or explicitly through with.key; it is still meaningful for
// a zero-length result, which must still know which empty shape to save.
func (t *Task) resolveItems(vars map[string]any) (items []engine.LoopItem, keyed bool, err error) {
	return resolveItems(t.items(), t.key(), vars)
}

// resolveItems is the pure implementation behind Task.resolveItems and
// validateItemsLiteral: vars is nil only when spec is fully literal,
// since a literal source is validated once at load time without any host
// in scope at all.
func resolveItems(spec *modules.ItemsSpec, key string, vars map[string]any) ([]engine.LoopItem, bool, error) {
	if spec.VarName == "" {
		if spec.LiteralMap != nil {
			return resolveDict(spec.LiteralMap, key)
		}
		return resolveList(spec.Literal, key)
	}
	value, err := lookupItemsSource(spec.VarName, vars)
	if err != nil {
		return nil, false, err
	}
	switch source := value.(type) {
	case []interface{}:
		return resolveList(source, key)
	case map[string]interface{}:
		return resolveDict(source, key)
	default:
		return nil, false, &InvalidItemsVariableError{Name: spec.VarName}
	}
}

// validateItemsLiteral checks a fully literal with.items source - one
// decoded content, nothing left to resolve at run time - against every
// D15 key rule at load time, before any host runs (missing, null,
// composite and colliding canonical keys).
func validateItemsLiteral(spec *modules.ItemsSpec, key string) error {
	if spec == nil || spec.VarName != "" {
		return nil
	}
	_, _, err := resolveItems(spec, key, nil)
	return err
}

// lookupItemsSource resolves name - a bare variable or a dotted path -
// against vars, reporting an undefined reference the same way regardless
// of whether name contains a dot.
func lookupItemsSource(name string, vars map[string]any) (any, error) {
	value, err := templar.Lookup(vars, name)
	if err != nil {
		var undefined *templar.UndefinedPathError
		if errors.As(err, &undefined) {
			return nil, &UndefinedItemsVariableError{Name: name}
		}
		return nil, err
	}
	return value, nil
}

// resolveList builds one engine.LoopItem per element of list, in original
// order, duplicates retained. An empty key leaves every item unkeyed -
// the ordered-list shape (D15). key "item" selects the element's own
// value as its canonical key; any other key expects every element to be
// a dictionary carrying that field.
func resolveList(list []interface{}, key string) ([]engine.LoopItem, bool, error) {
	keyed := key != ""
	items := make([]engine.LoopItem, len(list))
	seen := make(map[string]bool, len(list))
	for i, raw := range list {
		item := engine.LoopItem{Value: raw}
		if keyed {
			k, err := selectKey(raw, key)
			if err != nil {
				return nil, false, err
			}
			if seen[k] {
				return nil, false, &DuplicateItemKeyError{Key: k}
			}
			seen[k] = true
			item.Key = k
		}
		items[i] = item
	}
	return items, keyed, nil
}

// resolveDict builds one engine.LoopItem per entry of dict, in
// lexicographical key order (D15): the binding is {key, value}, and the
// canonical result key is always the entry's own key - with.key is
// redundant here, since there is nothing left to select.
func resolveDict(dict map[string]interface{}, key string) ([]engine.LoopItem, bool, error) {
	if key != "" {
		return nil, false, &RedundantKeySelectorError{}
	}
	keys := make([]string, 0, len(dict))
	for k := range dict {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	items := make([]engine.LoopItem, len(keys))
	for i, k := range keys {
		items[i] = engine.LoopItem{
			Value: map[string]interface{}{"key": k, "value": dict[k]},
			Key:   k,
		}
	}
	return items, true, nil
}

// selectKey resolves one list element's canonical key: key "item" uses
// the element's own value, any other key expects a dictionary element
// carrying that field.
func selectKey(raw any, key string) (string, error) {
	if key == "item" {
		return canonicalKey(raw, "item")
	}
	dict, ok := raw.(map[string]interface{})
	if !ok {
		return "", &MissingKeyFieldError{Key: key}
	}
	value, present := dict[key]
	if !present {
		return "", &MissingKeyFieldError{Key: key}
	}
	return canonicalKey(value, key)
}

// canonicalKey turns a scalar value into gear's one consistent string
// representation of it, rejecting null and composite values (D15).
func canonicalKey(value any, field string) (string, error) {
	switch v := value.(type) {
	case nil:
		return "", &NullKeyError{Key: field}
	case string:
		return v, nil
	case bool:
		return strconv.FormatBool(v), nil
	case int:
		return strconv.Itoa(v), nil
	case int64:
		return strconv.FormatInt(v, 10), nil
	case uint64:
		return strconv.FormatUint(v, 10), nil
	case float64:
		return strconv.FormatFloat(v, 'g', -1, 64), nil
	default:
		return "", &CompositeKeyError{Key: field}
	}
}
