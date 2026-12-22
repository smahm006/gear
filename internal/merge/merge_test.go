package merge

import (
	"reflect"
	"testing"

	"github.com/smahm006/gear/internal/yamlx"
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

	original := []any{"a", "b"}
	got_list := Layer(map[string]any{"items": original})
	got_list["items"].([]any)[0] = "mutated"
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

func TestLayerCopiesNestedYAMLMapsWithNumericKeys(t *testing.T) {
	var vars map[string]any
	if err := yamlx.Unmarshal("vars.yml", []byte("ports: {80: [http]}"), &vars); err != nil {
		t.Fatal(err)
	}
	got := Layer(vars)
	ports, ok := got["ports"].(map[any]any)
	if !ok {
		t.Fatalf("ports type = %T", got["ports"])
	}
	ports[80].([]any)[0] = "changed"
	if original := vars["ports"].(map[any]any)[80].([]any)[0]; original != "http" {
		t.Errorf("original = %v, want http", original)
	}
}
