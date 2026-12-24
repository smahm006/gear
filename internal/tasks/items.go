package tasks

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/templatex"
)

// UndefinedItemsVariableError reports with.items naming a variable that is
// not set in the task's effective vars.
type UndefinedItemsVariableError struct {
	Name string
}

func (e *UndefinedItemsVariableError) Error() string {
	return fmt.Sprintf("items: variable %q is not defined", e.Name)
}

// InvalidItemsVariableError reports a loop variable that cannot be iterated.
type InvalidItemsVariableError struct {
	Name string
}

func (e *InvalidItemsVariableError) Error() string {
	return fmt.Sprintf("items: variable %q does not resolve to a list or a mapping", e.Name)
}

// RedundantKeySelectorError reports an explicit key for an already keyed
// dictionary.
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

// NullKeyError reports a null loop key.
type NullKeyError struct {
	Key string
}

func (e *NullKeyError) Error() string {
	return fmt.Sprintf("key: %q is null", e.Key)
}

// CompositeKeyError reports a list or mapping used as a loop key.
type CompositeKeyError struct {
	Key string
}

func (e *CompositeKeyError) Error() string {
	return fmt.Sprintf("key: %q is not a scalar", e.Key)
}

// DuplicateItemKeyError reports a collision after converting loop keys to strings.
type DuplicateItemKeyError struct {
	Key string
}

func (e *DuplicateItemKeyError) Error() string {
	return fmt.Sprintf("items: duplicate key %q", e.Key)
}

// loop distinguishes omitted items from an explicit empty loop.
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

// resolveItems snapshots the host's loop input at task entry.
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

// validateItemsLiteral rejects invalid literal keys before any host runs.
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
	value, err := templatex.Lookup(vars, name)
	if err != nil {
		var undefined *templatex.UndefinedPathError
		if errors.As(err, &undefined) {
			return nil, &UndefinedItemsVariableError{Name: name}
		}
		return nil, err
	}
	return value, nil
}

// resolveList preserves list order and checks selected keys before iteration.
func resolveList(list []interface{}, key string) ([]engine.LoopItem, bool, error) {
	keyed := key != ""
	items := make([]engine.LoopItem, len(list))
	var seen map[string]bool
	if keyed {
		seen = make(map[string]bool, len(list))
	}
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

// resolveDict orders dictionary entries lexicographically by key.
func resolveDict(dict map[string]interface{}, key string) ([]engine.LoopItem, bool, error) {
	if key != "" {
		return nil, false, &RedundantKeySelectorError{}
	}
	keys := slices.Sorted(maps.Keys(dict))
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

// canonicalKey converts scalar keys to strings for duplicate detection and lookup.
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
