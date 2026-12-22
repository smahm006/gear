package templar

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
		{"lower", `{{ lower "HELLO" }}`, "hello"},
		{"upper", `{{ upper "hello" }}`, "HELLO"},
		{"trim", `{{ trim "  hi  " }}`, "hi"},
		{"trim_start", `{{ trim_start "  hi  " }}`, "hi  "},
		{"trim_end", `{{ trim_end "  hi  " }}`, "  hi"},
		{"whitespace pipeline", `{{ .hostname | trim | lower }}`, "web-01"},
		{"contains substring", `{{ contains "hello" "ell" }}`, true},
		{"contains list membership", `{{ contains .services "db" }}`, true},
		{"contains list miss", `{{ contains .services "nope" }}`, false},
		{"starts_with true", `{{ starts_with "web-01" "web" }}`, true},
		{"starts_with false", `{{ starts_with "web-01" "db" }}`, false},
		{"ends_with true", `{{ ends_with "web-01" "01" }}`, true},
		{"ends_with false", `{{ ends_with "web-01" "02" }}`, false},
		{"replace", `{{ replace "web-01" "-" "_" }}`, "web_01"},
		{"split", `{{ split "a,b,c" "," }}`, []interface{}{"a", "b", "c"}},
		{"join", `{{ join .services "," }}`, "web,db,cache"},
		{"len string", `{{ len "hello" }}`, int64(5)},
		{"len empty string", `{{ len .empty }}`, int64(0)},
		{"len list", `{{ len .services }}`, int64(3)},
		{"len map", `{{ len .data }}`, int64(2)},
		{"index list zero-based", `{{ index .services 0 }}`, "web"},
		{"index list last", `{{ index .services 2 }}`, "cache"},
		{"index map punctuation key", `{{ index .data "my-key" }}`, "value"},
		{"index chained field traversal", `{{ index .data "nested" "inner" }}`, int64(7)},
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
		{"pipeline in text", `host={{ .hostname | trim | lower }}`, "host=web-01"},
		{"join in text", `services={{ join .services "," }}`, "services=web,db,cache"},
		{"len in text", `count={{ len .services }}`, "count=3"},
		{"index in text", `first={{ index .services 0 }}`, "first=web"},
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
		{"lower rejects non-string", `{{ lower 1 }}`},
		{"upper rejects bool", `{{ upper true }}`},
		{"starts_with rejects non-string prefix", `{{ starts_with "x" 1 }}`},
		{"replace rejects non-string", `{{ replace "x" 1 "y" }}`},
		{"split rejects non-string sep", `{{ split "a,b" 1 }}`},
		{"join rejects non-list", `{{ join "x" "," }}`},
		{"join rejects mixed-type list", `{{ join .mixed "," }}`},
		{"len rejects number", `{{ len 1 }}`},
		{"len rejects bool", `{{ len true }}`},
		{"index rejects missing key", `{{ index .data "missing" }}`},
		{"index rejects out-of-range", `{{ index .services 5 }}`},
		{"index rejects negative", `{{ index .services -1 }}`},
		{"index rejects string key on list", `{{ index .services "x" }}`},
		{"index rejects int key on map", `{{ index .data 1 }}`},
		{"index rejects indexing a scalar", `{{ index 1 0 }}`},
		{"index rejects too few arguments", `{{ index .services }}`},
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
