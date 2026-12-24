package variables

import (
	"reflect"
	"testing"

	"github.com/smahm006/gear/internal/yamlx"
)

func TestMergeNestedMappings(t *testing.T) {
	base := map[string]any{
		"server": map[string]any{
			"port":    80,
			"host":    "example.com",
			"timeout": 30,
		},
		"siblingTop": "untouched",
	}
	overlay := map[string]any{
		"server": map[string]any{
			"port": 443,
		},
	}

	got := Merge(base, overlay)

	want := map[string]any{
		"server": map[string]any{
			"port":    443,
			"host":    "example.com",
			"timeout": 30,
		},
		"siblingTop": "untouched",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Merge() = %#v, want %#v", got, want)
	}
}

func TestMergeReplacesListsWholesale(t *testing.T) {
	base := map[string]any{"items": []any{"a", "b", "c"}}
	overlay := map[string]any{"items": []any{"x"}}

	got := Merge(base, overlay)

	want := map[string]any{"items": []any{"x"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Merge() = %#v, want %#v", got, want)
	}
}

func TestMergeReplacesMismatchedTypes(t *testing.T) {
	base := map[string]any{"value": map[string]any{"nested": true}}
	overlay := map[string]any{"value": "now a string"}

	got := Merge(base, overlay)

	if got["value"] != "now a string" {
		t.Fatalf("Merge()[value] = %#v, want %q", got["value"], "now a string")
	}
}

func TestMergePreservesExplicitNull(t *testing.T) {
	base := map[string]any{"password": "secret"}
	overlay := map[string]any{"password": nil}

	got := Merge(base, overlay)

	value, present := got["password"]
	if !present {
		t.Fatal("Merge() dropped an explicitly null key")
	}
	if value != nil {
		t.Fatalf("Merge()[password] = %#v, want nil", value)
	}
}

func TestMergePreservesTemplateLookingLiterals(t *testing.T) {
	base := map[string]any{}
	overlay := map[string]any{"msg": "{{ .hostname }}"}

	got := Merge(base, overlay)

	if got["msg"] != "{{ .hostname }}" {
		t.Fatalf("Merge()[msg] = %#v, want literal template text unchanged", got["msg"])
	}
}

func TestMergeDoesNotAliasInputs(t *testing.T) {
	base := map[string]any{"server": map[string]any{"port": 80}}
	overlay := map[string]any{"server": map[string]any{"name": "web"}}

	got := Merge(base, overlay)

	nested := got["server"].(map[string]any)
	nested["port"] = 9999

	if base["server"].(map[string]any)["port"] != 80 {
		t.Fatal("Merge() aliased base's nested map into the result")
	}

	original := []any{"a", "b"}
	got_list := Merge(map[string]any{"items": original})
	got_list["items"].([]any)[0] = "mutated"
	if original[0] != "a" {
		t.Fatal("Merge() aliased overlay's list into the result")
	}
}

func TestMergeNilInputs(t *testing.T) {
	if got := Merge(nil, nil); len(got) != 0 {
		t.Fatalf("Merge(nil, nil) = %#v, want empty map", got)
	}
	if got := Merge(nil, map[string]any{"a": 1}); got["a"] != 1 {
		t.Fatalf("Merge(nil, overlay) = %#v, want overlay's values", got)
	}
	if got := Merge(map[string]any{"a": 1}, nil); got["a"] != 1 {
		t.Fatalf("Merge(base, nil) = %#v, want base's values", got)
	}
}

func TestMergeCopiesNestedYAMLMapsWithNumericKeys(t *testing.T) {
	var vars map[string]any
	if err := yamlx.Unmarshal("vars.yml", []byte("ports: {80: [http]}"), &vars); err != nil {
		t.Fatal(err)
	}
	got := Merge(vars)
	ports, ok := got["ports"].(map[any]any)
	if !ok {
		t.Fatalf("ports type = %T", got["ports"])
	}
	ports[80].([]any)[0] = "changed"
	if original := vars["ports"].(map[any]any)[80].([]any)[0]; original != "http" {
		t.Errorf("original = %v, want http", original)
	}
}
