package templatex

import (
	"errors"
	"reflect"
	"testing"
)

func TestCollectionHelpers(t *testing.T) {
	vars := map[string]interface{}{
		"services": []interface{}{"web", "db", "cache"},
		"data":     map[string]interface{}{"my-key": map[string]interface{}{"inner": int64(7)}, "other": "value"},
	}
	tests := []struct {
		name string
		expr string
		want any
	}{
		{name: "trim_start", expr: `{{ trim_start "  hi  " }}`, want: "hi  "},
		{name: "trim_end", expr: `{{ trim_end "  hi  " }}`, want: "  hi"},
		{name: "contains substring", expr: `{{ contains "hello" "ell" }}`, want: true},
		{name: "contains list membership", expr: `{{ contains .services "db" }}`, want: true},
		{name: "contains list miss", expr: `{{ contains .services "nope" }}`, want: false},
		{name: "starts_with false", expr: `{{ starts_with "web-01" "db" }}`, want: false},
		{name: "ends_with false", expr: `{{ ends_with "web-01" "02" }}`, want: false},
		{name: "split", expr: `{{ split "a,b,c" "," }}`, want: []interface{}{"a", "b", "c"}},
		{name: "len string", expr: `{{ len "hello" }}`, want: int64(5)},
		{name: "len map", expr: `{{ len .data }}`, want: int64(2)},
		{name: "index list last", expr: `{{ index .services 2 }}`, want: "cache"},
		{name: "index chained field traversal", expr: `{{ index .data "my-key" "inner" }}`, want: int64(7)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Resolve(tc.expr, vars)

			if err != nil {
				t.Fatalf("Resolve(%q): %v", tc.expr, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Resolve(%q) = %#v (%T), want %#v (%T)", tc.expr, got, got, tc.want, tc.want)
			}
		})
	}
}

func TestCollectionHelpersRejectInvalidArguments(t *testing.T) {
	vars := map[string]any{
		"services": []any{"web", "db"},
		"data":     map[string]any{"a": int64(1)},
		"mixed":    []any{"web", int64(1)},
		"ports":    map[int]string{80: "http"},
	}
	tests := []struct {
		name string
		expr string
		op   string
	}{
		{name: "lower rejects non-string", expr: `{{ lower 1 }}`, op: "lower"},
		{name: "starts_with rejects non-string prefix", expr: `{{ starts_with "x" 1 }}`, op: "starts_with"},
		{name: "replace rejects non-string", expr: `{{ replace "x" 1 "y" }}`, op: "replace"},
		{name: "join rejects non-list", expr: `{{ join "x" "," }}`, op: "join"},
		{name: "join rejects mixed-type list", expr: `{{ join .mixed "," }}`, op: "join"},
		{name: "len rejects number", expr: `{{ len 1 }}`, op: "len"},
		{name: "index rejects missing key", expr: `{{ index .data "missing" }}`, op: "index"},
		{name: "index rejects out-of-range", expr: `{{ index .services 5 }}`, op: "index"},
		{name: "index rejects negative", expr: `{{ index .services -1 }}`, op: "index"},
		{name: "index rejects string key on list", expr: `{{ index .services "x" }}`, op: "index"},
		{name: "index rejects int key on map", expr: `{{ index .data 1 }}`, op: "index"},
		{name: "index rejects indexing a scalar", expr: `{{ index 1 0 }}`, op: "index"},
		{name: "index rejects too few arguments", expr: `{{ index .services }}`, op: "index"},
		{name: "string index on an integer-keyed map", expr: `{{ index .ports "80" }}`, op: "index"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Resolve(tc.expr, vars)

			var collection_err *CollectionError
			if !errors.As(err, &collection_err) {
				t.Fatalf("Resolve(%q): got %T %v, want *CollectionError", tc.expr, err, err)
			}
			if collection_err.Op != tc.op {
				t.Errorf("Resolve(%q): Op = %q, want %q", tc.expr, collection_err.Op, tc.op)
			}
		})
	}
}
