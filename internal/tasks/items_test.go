// Tests for D15's five item-source shapes and their key selection,
// validation and ordering rules - resolveItems and validateItemsLiteral,
// decoupled from any particular host or engine wiring.

package tasks

import (
	"errors"
	"testing"

	"github.com/smahm006/gear/internal/tasks/modules"
)

func scalarList(values ...interface{}) *modules.ItemsSpec {
	return &modules.ItemsSpec{Literal: values}
}

func dictSpec(m map[string]interface{}) *modules.ItemsSpec {
	return &modules.ItemsSpec{LiteralMap: m}
}

func TestResolveItemsScalarListNoKeyIsOrderedUnkeyed(t *testing.T) {
	items, keyed, err := resolveItems(scalarList("nginx", "redis", "nginx"), "", nil)
	if err != nil {
		t.Fatalf("resolveItems: %v", err)
	}
	if keyed {
		t.Fatal("keyed = true, want false - no key was selected")
	}
	if len(items) != 3 || items[0].Value != "nginx" || items[2].Value != "nginx" {
		t.Fatalf("items = %+v, want [nginx redis nginx] with duplicates retained", items)
	}
}

func TestResolveItemsScalarListKeyItemKeysByOwnValue(t *testing.T) {
	items, keyed, err := resolveItems(scalarList("nginx", "redis", "postgres"), "item", nil)
	if err != nil {
		t.Fatalf("resolveItems: %v", err)
	}
	if !keyed {
		t.Fatal("keyed = false, want true")
	}
	want := map[string]string{"nginx": "nginx", "redis": "redis", "postgres": "postgres"}
	for _, it := range items {
		if it.Key != want[it.Value.(string)] {
			t.Errorf("item %v: Key = %q, want %q", it.Value, it.Key, it.Value)
		}
	}
}

func TestResolveItemsListOfDictsNoKeyBindsWholeDict(t *testing.T) {
	spec := scalarList(
		map[string]interface{}{"name": "web01", "port": 80},
		map[string]interface{}{"name": "web02", "port": 81},
	)
	items, keyed, err := resolveItems(spec, "", nil)
	if err != nil {
		t.Fatalf("resolveItems: %v", err)
	}
	if keyed {
		t.Fatal("keyed = true, want false")
	}
	first := items[0].Value.(map[string]interface{})
	if first["name"] != "web01" {
		t.Fatalf("items[0] = %+v, want the original dictionary bound whole", first)
	}
}

func TestResolveItemsListOfDictsKeyedByNamedField(t *testing.T) {
	spec := scalarList(
		map[string]interface{}{"name": "web01", "port": 80},
		map[string]interface{}{"name": "web02", "port": 81},
	)
	items, keyed, err := resolveItems(spec, "name", nil)
	if err != nil {
		t.Fatalf("resolveItems: %v", err)
	}
	if !keyed {
		t.Fatal("keyed = false, want true")
	}
	if items[0].Key != "web01" || items[1].Key != "web02" {
		t.Fatalf("keys = %q, %q, want web01, web02", items[0].Key, items[1].Key)
	}
	// The binding stays the original dictionary, not just the field value.
	if items[0].Value.(map[string]interface{})["port"] != 80 {
		t.Fatalf("items[0].Value = %+v, want the whole original dictionary", items[0].Value)
	}
}

func TestResolveItemsDirectDictionaryAutoKeyedSortedOrder(t *testing.T) {
	spec := dictSpec(map[string]interface{}{"b": 2, "a": 1, "c": 3})
	items, keyed, err := resolveItems(spec, "", nil)
	if err != nil {
		t.Fatalf("resolveItems: %v", err)
	}
	if !keyed {
		t.Fatal("keyed = false, want true - a dictionary is always keyed")
	}
	if len(items) != 3 {
		t.Fatalf("items = %+v, want 3 entries", items)
	}
	gotKeys := []string{items[0].Key, items[1].Key, items[2].Key}
	wantKeys := []string{"a", "b", "c"}
	for i := range wantKeys {
		if gotKeys[i] != wantKeys[i] {
			t.Fatalf("keys = %v, want lexicographical order %v", gotKeys, wantKeys)
		}
	}
	bound := items[1].Value.(map[string]interface{})
	if bound["key"] != "b" || bound["value"] != 2 {
		t.Fatalf("items[1].Value = %+v, want {key: b, value: 2}", bound)
	}
}

func TestResolveItemsDirectDictionaryRejectsRedundantKey(t *testing.T) {
	spec := dictSpec(map[string]interface{}{"a": 1})
	_, _, err := resolveItems(spec, "name", nil)
	var redundant *RedundantKeySelectorError
	if !errors.As(err, &redundant) {
		t.Fatalf("expected *RedundantKeySelectorError, got %T: %v", err, err)
	}
}

func TestResolveItemsRejectsDuplicateExplicitKeys(t *testing.T) {
	spec := scalarList(
		map[string]interface{}{"name": "web01"},
		map[string]interface{}{"name": "web01"},
	)
	_, _, err := resolveItems(spec, "name", nil)
	var dup *DuplicateItemKeyError
	if !errors.As(err, &dup) {
		t.Fatalf("expected *DuplicateItemKeyError, got %T: %v", err, err)
	}
}

func TestResolveItemsRejectsMissingKeyField(t *testing.T) {
	spec := scalarList(map[string]interface{}{"other": "x"})
	_, _, err := resolveItems(spec, "name", nil)
	var missing *MissingKeyFieldError
	if !errors.As(err, &missing) {
		t.Fatalf("expected *MissingKeyFieldError, got %T: %v", err, err)
	}
}

func TestResolveItemsRejectsNullKeyField(t *testing.T) {
	spec := scalarList(map[string]interface{}{"name": nil})
	_, _, err := resolveItems(spec, "name", nil)
	var null *NullKeyError
	if !errors.As(err, &null) {
		t.Fatalf("expected *NullKeyError, got %T: %v", err, err)
	}
}

func TestResolveItemsRejectsCompositeKeyField(t *testing.T) {
	spec := scalarList(map[string]interface{}{"name": []interface{}{"x"}})
	_, _, err := resolveItems(spec, "name", nil)
	var composite *CompositeKeyError
	if !errors.As(err, &composite) {
		t.Fatalf("expected *CompositeKeyError, got %T: %v", err, err)
	}
}

func TestResolveItemsScalarKeyItemRejectsCompositeValue(t *testing.T) {
	spec := scalarList(map[string]interface{}{"name": "web01"})
	_, _, err := resolveItems(spec, "item", nil)
	var composite *CompositeKeyError
	if !errors.As(err, &composite) {
		t.Fatalf("expected *CompositeKeyError for key:item on a dict element, got %T: %v", err, err)
	}
}

func TestResolveItemsFromVariableBareName(t *testing.T) {
	vars := map[string]any{"my_list": []interface{}{"x", "y"}}
	items, keyed, err := resolveItems(&modules.ItemsSpec{VarName: "my_list"}, "", vars)
	if err != nil {
		t.Fatalf("resolveItems: %v", err)
	}
	if keyed || len(items) != 2 || items[0].Value != "x" {
		t.Fatalf("items = %+v, keyed = %v, want [x y] unkeyed", items, keyed)
	}
}

func TestResolveItemsFromVariableDottedPath(t *testing.T) {
	vars := map[string]any{"nested": map[string]any{"list": []interface{}{"a", "b"}}}
	items, _, err := resolveItems(&modules.ItemsSpec{VarName: "nested.list"}, "", vars)
	if err != nil {
		t.Fatalf("resolveItems: %v", err)
	}
	if len(items) != 2 || items[0].Value != "a" {
		t.Fatalf("items = %+v, want [a b] resolved through a dotted path", items)
	}
}

func TestResolveItemsUndefinedVariable(t *testing.T) {
	_, _, err := resolveItems(&modules.ItemsSpec{VarName: "missing"}, "", nil)
	var undefined *UndefinedItemsVariableError
	if !errors.As(err, &undefined) {
		t.Fatalf("expected *UndefinedItemsVariableError, got %T: %v", err, err)
	}
}

func TestResolveItemsVariableNotAListOrMapping(t *testing.T) {
	vars := map[string]any{"scalar": "just a string"}
	_, _, err := resolveItems(&modules.ItemsSpec{VarName: "scalar"}, "", vars)
	var invalid *InvalidItemsVariableError
	if !errors.As(err, &invalid) {
		t.Fatalf("expected *InvalidItemsVariableError, got %T: %v", err, err)
	}
}

func TestResolveItemsEmptyListIsZeroLengthNotError(t *testing.T) {
	items, keyed, err := resolveItems(&modules.ItemsSpec{Literal: []interface{}{}}, "", nil)
	if err != nil {
		t.Fatalf("resolveItems: %v", err)
	}
	if keyed || len(items) != 0 {
		t.Fatalf("items = %+v, keyed = %v, want zero-length unkeyed result", items, keyed)
	}
}

func TestResolveItemsEmptyDictionaryIsZeroLengthKeyed(t *testing.T) {
	items, keyed, err := resolveItems(&modules.ItemsSpec{LiteralMap: map[string]interface{}{}}, "", nil)
	if err != nil {
		t.Fatalf("resolveItems: %v", err)
	}
	if !keyed || len(items) != 0 {
		t.Fatalf("items = %+v, keyed = %v, want zero-length keyed result", items, keyed)
	}
}

func TestValidateItemsLiteralCatchesLoadTimeErrors(t *testing.T) {
	spec := scalarList(map[string]interface{}{"name": "web01"}, map[string]interface{}{"name": "web01"})
	if err := validateItemsLiteral(spec, "name"); err == nil {
		t.Fatal("expected validateItemsLiteral to catch a duplicate key without any host vars")
	}
}

func TestValidateItemsLiteralSkipsVariableSources(t *testing.T) {
	// Nothing to check statically - resolution happens per host at run time.
	if err := validateItemsLiteral(&modules.ItemsSpec{VarName: "my_list"}, ""); err != nil {
		t.Fatalf("validateItemsLiteral on a variable source: %v", err)
	}
}

func TestValidateItemsLiteralNilSpecIsNoOp(t *testing.T) {
	if err := validateItemsLiteral(nil, ""); err != nil {
		t.Fatalf("validateItemsLiteral(nil): %v", err)
	}
}
