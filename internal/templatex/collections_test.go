package templatex

import (
	"reflect"
	"testing"
)

func TestCollectionHelpersTyped(t *testing.T) {
	vars := map[string]interface{}{
		"hostname": "  Web-01  ",
		"services": []interface{}{"web", "db", "cache"},
		"data":     map[string]interface{}{"my-key": "value", "nested": map[string]interface{}{"inner": int64(7)}},
		"empty":    "",
	}
	tests := []struct {
		name string
		expr string
		want any
	}{
		{name: "lower", expr: `{{ lower "HELLO" }}`, want: "hello"},
		{name: "upper", expr: `{{ upper "hello" }}`, want: "HELLO"},
		{name: "trim", expr: `{{ trim "  hi  " }}`, want: "hi"},
		{name: "trim_start", expr: `{{ trim_start "  hi  " }}`, want: "hi  "},
		{name: "trim_end", expr: `{{ trim_end "  hi  " }}`, want: "  hi"},
		{name: "whitespace pipeline", expr: `{{ .hostname | trim | lower }}`, want: "web-01"},
		{name: "contains substring", expr: `{{ contains "hello" "ell" }}`, want: true},
		{name: "contains list membership", expr: `{{ contains .services "db" }}`, want: true},
		{name: "contains list miss", expr: `{{ contains .services "nope" }}`, want: false},
		{name: "starts_with true", expr: `{{ starts_with "web-01" "web" }}`, want: true},
		{name: "starts_with false", expr: `{{ starts_with "web-01" "db" }}`, want: false},
		{name: "ends_with true", expr: `{{ ends_with "web-01" "01" }}`, want: true},
		{name: "ends_with false", expr: `{{ ends_with "web-01" "02" }}`, want: false},
		{name: "replace", expr: `{{ replace "web-01" "-" "_" }}`, want: "web_01"},
		{name: "split", expr: `{{ split "a,b,c" "," }}`, want: []interface{}{"a", "b", "c"}},
		{name: "join", expr: `{{ join .services "," }}`, want: "web,db,cache"},
		{name: "len string", expr: `{{ len "hello" }}`, want: int64(5)},
		{name: "len empty string", expr: `{{ len .empty }}`, want: int64(0)},
		{name: "len list", expr: `{{ len .services }}`, want: int64(3)},
		{name: "len map", expr: `{{ len .data }}`, want: int64(2)},
		{name: "index list zero-based", expr: `{{ index .services 0 }}`, want: "web"},
		{name: "index list last", expr: `{{ index .services 2 }}`, want: "cache"},
		{name: "index map punctuation key", expr: `{{ index .data "my-key" }}`, want: "value"},
		{name: "index chained field traversal", expr: `{{ index .data "nested" "inner" }}`, want: int64(7)},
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

func TestCollectionHelpersRendered(t *testing.T) {
	vars := map[string]interface{}{
		"hostname": "  Web-01  ",
		"services": []interface{}{"web", "db", "cache"},
	}
	tests := []struct {
		name string
		expr string
		want string
	}{
		{name: "pipeline in text", expr: `host={{ .hostname | trim | lower }}`, want: "host=web-01"},
		{name: "join in text", expr: `services={{ join .services "," }}`, want: "services=web,db,cache"},
		{name: "len in text", expr: `count={{ len .services }}`, want: "count=3"},
		{name: "index in text", expr: `first={{ index .services 0 }}`, want: "first=web"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Render(tc.expr, vars)
			if err != nil {
				t.Fatalf("Render(%q): %v", tc.expr, err)
			}
			if got != tc.want {
				t.Errorf("Render(%q) = %q, want %q", tc.expr, got, tc.want)
			}
		})
	}
}

func TestCollectionHelpersRejected(t *testing.T) {
	vars := map[string]interface{}{
		"services": []interface{}{"web", "db"},
		"data":     map[string]interface{}{"a": int64(1)},
		"mixed":    []interface{}{"web", int64(1)},
	}
	tests := []struct {
		name string
		expr string
	}{
		{name: "lower rejects non-string", expr: `{{ lower 1 }}`},
		{name: "upper rejects bool", expr: `{{ upper true }}`},
		{name: "starts_with rejects non-string prefix", expr: `{{ starts_with "x" 1 }}`},
		{name: "replace rejects non-string", expr: `{{ replace "x" 1 "y" }}`},
		{name: "split rejects non-string sep", expr: `{{ split "a,b" 1 }}`},
		{name: "join rejects non-list", expr: `{{ join "x" "," }}`},
		{name: "join rejects mixed-type list", expr: `{{ join .mixed "," }}`},
		{name: "len rejects number", expr: `{{ len 1 }}`},
		{name: "len rejects bool", expr: `{{ len true }}`},
		{name: "index rejects missing key", expr: `{{ index .data "missing" }}`},
		{name: "index rejects out-of-range", expr: `{{ index .services 5 }}`},
		{name: "index rejects negative", expr: `{{ index .services -1 }}`},
		{name: "index rejects string key on list", expr: `{{ index .services "x" }}`},
		{name: "index rejects int key on map", expr: `{{ index .data 1 }}`},
		{name: "index rejects indexing a scalar", expr: `{{ index 1 0 }}`},
		{name: "index rejects too few arguments", expr: `{{ index .services }}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Resolve(tc.expr, vars)
			if err == nil {
				t.Fatalf("Resolve(%q): expected an error, got none", tc.expr)
			}
		})
	}
}

func TestCollectionHelpersInCondition(t *testing.T) {
	vars := map[string]interface{}{
		"hostname": "  Web-01  ",
		"services": []interface{}{"web", "db"},
		"data":     map[string]interface{}{"role": "web"},
	}
	tests := []struct {
		expr string
		want bool
	}{
		{expr: `eq (.hostname | trim | lower) "web-01"`, want: true},
		{expr: `starts_with "web-01" "web"`, want: true},
		{expr: `ends_with "web-01" "02"`, want: false},
		{expr: `contains .services "db"`, want: true},
		{expr: `eq (len .services) 2`, want: true},
		{expr: `eq (index .services 0) "web"`, want: true},
		{expr: `eq (index .data "role") "web"`, want: true},
	}
	for _, tc := range tests {
		t.Run(tc.expr, func(t *testing.T) {
			if got := evalCondition(t, tc.expr, vars); got != tc.want {
				t.Errorf("Eval(%q) = %v, want %v", tc.expr, got, tc.want)
			}
		})
	}
}

func TestCollectionHelpersRejectedInCondition(t *testing.T) {
	vars := map[string]interface{}{
		"services": []interface{}{"web", "db"},
	}
	tests := []struct{ expr string }{
		{expr: `eq (index .services 5) "web"`},
		{expr: `eq (len true) 1`},
	}
	for _, tc := range tests {
		t.Run(tc.expr, func(t *testing.T) {
			cond, err := ParseCondition(tc.expr)
			if err != nil {
				t.Fatalf("ParseCondition(%q): %v", tc.expr, err)
			}
			if _, err := cond.Eval(vars); err == nil {
				t.Fatalf("Eval(%q): expected an error, got none", tc.expr)
			}
		})
	}
}

func TestIndexRejectsIncompatibleMapKey(t *testing.T) {
	vars := map[string]any{"ports": map[int]string{80: "http"}}
	if _, err := Resolve(`{{ index .ports "80" }}`, vars); err == nil {
		t.Error("Resolve accepted a string index on an integer-keyed map")
	}
}
