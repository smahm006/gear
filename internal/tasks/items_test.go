package tasks

import (
	"errors"
	"reflect"
	"testing"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/tasks/modules"
)

func TestResolveItems(t *testing.T) {
	web01 := map[string]any{"name": "web01", "port": 80}
	web02 := map[string]any{"name": "web02", "port": 81}
	for _, tt := range []struct {
		name      string
		spec      modules.ItemsSpec
		key       string
		want      []engine.LoopItem
		wantKeyed bool
	}{
		{
			name: "ordered duplicates",
			spec: modules.ItemsSpec{Literal: []any{"nginx", "redis", "nginx"}},
			want: []engine.LoopItem{{Value: "nginx"}, {Value: "redis"}, {Value: "nginx"}},
		},
		{
			name:      "keyed by field",
			spec:      modules.ItemsSpec{Literal: []any{web01, web02}},
			key:       "name",
			want:      []engine.LoopItem{{Key: "web01", Value: web01}, {Key: "web02", Value: web02}},
			wantKeyed: true,
		},
		{
			name: "sorted dictionary",
			spec: modules.ItemsSpec{LiteralMap: map[string]any{"b": 2, "a": 1, "c": 3}},
			want: []engine.LoopItem{
				{Key: "a", Value: map[string]any{"key": "a", "value": 1}},
				{Key: "b", Value: map[string]any{"key": "b", "value": 2}},
				{Key: "c", Value: map[string]any{"key": "c", "value": 3}},
			},
			wantKeyed: true,
		},
		{
			name:      "empty dictionary",
			spec:      modules.ItemsSpec{LiteralMap: map[string]any{}},
			want:      []engine.LoopItem{},
			wantKeyed: true,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, keyed, err := resolveItems(&tt.spec, tt.key, nil)

			if err != nil {
				t.Fatalf("resolveItems: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) || keyed != tt.wantKeyed {
				t.Errorf("resolveItems = %+v, keyed %t, want %+v, keyed %t", got, keyed, tt.want, tt.wantKeyed)
			}
		})
	}
}

func TestResolveItemsRejectsInvalidInput(t *testing.T) {
	for _, tt := range []struct {
		name string
		spec modules.ItemsSpec
		key  string
		vars map[string]any
		want error
	}{
		{
			name: "redundant key",
			spec: modules.ItemsSpec{LiteralMap: map[string]any{"a": 1}},
			key:  "name",
			want: &RedundantKeySelectorError{},
		},
		{
			name: "missing field",
			spec: modules.ItemsSpec{Literal: []any{map[string]any{"other": "x"}}},
			key:  "name",
			want: &MissingKeyFieldError{Key: "name"},
		},
		{
			name: "null key",
			spec: modules.ItemsSpec{Literal: []any{map[string]any{"name": nil}}},
			key:  "name",
			want: &NullKeyError{Key: "name"},
		},
		{
			name: "composite key",
			spec: modules.ItemsSpec{Literal: []any{map[string]any{"name": []any{"x"}}}},
			key:  "name",
			want: &CompositeKeyError{Key: "name"},
		},
		{
			name: "scalar source",
			spec: modules.ItemsSpec{VarName: "scalar"},
			vars: map[string]any{"scalar": "just a string"},
			want: &InvalidItemsVariableError{Name: "scalar"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := resolveItems(&tt.spec, tt.key, tt.vars)

			if !reflect.DeepEqual(err, tt.want) {
				t.Errorf("resolveItems error = %#v, want %#v", err, tt.want)
			}
		})
	}
}

func TestValidateItemsLiteral(t *testing.T) {
	t.Run("duplicate key", func(t *testing.T) {
		web01 := map[string]any{"name": "web01"}

		err := validateItemsLiteral(&modules.ItemsSpec{Literal: []any{web01, web01}}, "name")

		var duplicate *DuplicateItemKeyError
		if !errors.As(err, &duplicate) || duplicate.Key != "web01" {
			t.Errorf("validateItemsLiteral = %v, want *DuplicateItemKeyError for web01", err)
		}
	})

	t.Run("variable source", func(t *testing.T) {
		// Each host resolves the variable at run time.
		err := validateItemsLiteral(&modules.ItemsSpec{VarName: "my_list"}, "")

		if err != nil {
			t.Errorf("validateItemsLiteral = %v, want nil", err)
		}
	})
}
