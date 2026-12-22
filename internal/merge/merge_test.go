package merge

import (
	"reflect"
	"testing"
)

func TestLayerNestedMerge(t *testing.T) {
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

	got := Layer(base, overlay)

	want := map[string]any{
		"server": map[string]any{
			"port":    443,
			"host":    "example.com",
			"timeout": 30,
		},
		"siblingTop": "untouched",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Layer() = %#v, want %#v", got, want)
	}
}

func TestLayerReplacesListsWholesale(t *testing.T) {
	base := map[string]any{"items": []any{"a", "b", "c"}}
	overlay := map[string]any{"items": []any{"x"}}

	got := Layer(base, overlay)

	want := map[string]any{"items": []any{"x"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Layer() = %#v, want %#v", got, want)
	}
}

func TestLayerReplacesMismatchedTypes(t *testing.T) {
	base := map[string]any{"value": map[string]any{"nested": true}}
	overlay := map[string]any{"value": "now a string"}

	got := Layer(base, overlay)

	if got["value"] != "now a string" {
		t.Fatalf("Layer()[value] = %#v, want %q", got["value"], "now a string")
	}
}

func TestLayerPreservesExplicitNull(t *testing.T) {
	base := map[string]any{"password": "secret"}
	overlay := map[string]any{"password": nil}

	got := Layer(base, overlay)

	value, present := got["password"]
	if !present {
		t.Fatal("Layer() dropped an explicitly null key")
	}
	if value != nil {
		t.Fatalf("Layer()[password] = %#v, want nil", value)
	}
}

func TestLayerPreservesTemplateLookingLiterals(t *testing.T) {
	base := map[string]any{}
	overlay := map[string]any{"msg": "{{ .hostname }}"}

	got := Layer(base, overlay)

	if got["msg"] != "{{ .hostname }}" {
		t.Fatalf("Layer()[msg] = %#v, want literal template text unchanged", got["msg"])
	}
}

func TestLayerDoesNotAliasInputs(t *testing.T) {
	base := map[string]any{"server": map[string]any{"port": 80}}
	overlay := map[string]any{"server": map[string]any{"name": "web"}}

	got := Layer(base, overlay)

	nested := got["server"].(map[string]any)
	nested["port"] = 9999

	if base["server"].(map[string]any)["port"] != 80 {
		t.Fatal("Layer() aliased base's nested map into the result")
	}

	gotList := Layer(map[string]any{}, map[string]any{"items": []any{"a", "b"}})
	gotList["items"].([]any)[0] = "mutated"
	original := []any{"a", "b"}
	overlayList := map[string]any{"items": original}
	Layer(map[string]any{}, overlayList)
	if original[0] != "a" {
		t.Fatal("Layer() aliased overlay's list into the result")
	}
}

func TestLayerNilInputs(t *testing.T) {
	if got := Layer(nil, nil); len(got) != 0 {
		t.Fatalf("Layer(nil, nil) = %#v, want empty map", got)
	}
	if got := Layer(nil, map[string]any{"a": 1}); got["a"] != 1 {
		t.Fatalf("Layer(nil, overlay) = %#v, want overlay's values", got)
	}
	if got := Layer(map[string]any{"a": 1}, nil); got["a"] != 1 {
		t.Fatalf("Layer(base, nil) = %#v, want base's values", got)
	}
}
