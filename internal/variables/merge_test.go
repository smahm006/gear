package variables

import (
	"reflect"
	"testing"

	"github.com/smahm006/gear/internal/yamlx"
)

func TestMerge(t *testing.T) {
	for _, tt := range []struct {
		name   string
		layers []map[string]any
		want   map[string]any
	}{
		{
			name: "nested mapping",
			layers: []map[string]any{
				{"server": map[string]any{"port": 80, "host": "example.com", "timeout": 30}, "siblingTop": "untouched"},
				{"server": map[string]any{"port": 443}},
			},
			want: map[string]any{"server": map[string]any{"port": 443, "host": "example.com", "timeout": 30}, "siblingTop": "untouched"},
		},
		{
			name: "list",
			layers: []map[string]any{
				{"items": []any{"a", "b", "c"}},
				{"items": []any{"{{ .hostname }}"}, "msg": "{{ .hostname }}"},
			},
			want: map[string]any{"items": []any{"{{ .hostname }}"}, "msg": "{{ .hostname }}"},
		},
		{
			name: "mismatched type",
			layers: []map[string]any{
				{"value": map[string]any{"nested": true}},
				{"value": "now a string"},
			},
			want: map[string]any{"value": "now a string"},
		},
		{
			name: "null",
			layers: []map[string]any{
				{"password": "secret"},
				{"password": nil},
			},
			want: map[string]any{"password": nil},
		},
		{
			name:   "nil layer",
			layers: []map[string]any{nil, {"a": 1}, nil},
			want:   map[string]any{"a": 1},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			layers := tt.layers

			got := Merge(layers...)

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Merge() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestMergeCopiesInputs(t *testing.T) {
	t.Run("mappings and lists", func(t *testing.T) {
		base := map[string]any{"server": map[string]any{"port": 80}}
		overlay := map[string]any{"server": map[string]any{"name": "web"}}
		original := []any{"a", "b"}

		got := Merge(base, overlay)
		got["server"].(map[string]any)["port"] = 9999
		got_list := Merge(map[string]any{"items": original})
		got_list["items"].([]any)[0] = "mutated"

		if base["server"].(map[string]any)["port"] != 80 {
			t.Error("Merge() aliased base's nested map into the result")
		}
		if original[0] != "a" {
			t.Error("Merge() aliased overlay's list into the result")
		}
	})
	t.Run("numeric keys", func(t *testing.T) {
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
	})
}
