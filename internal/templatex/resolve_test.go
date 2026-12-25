package templatex

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestResolveValues(t *testing.T) {
	vars := map[string]any{
		"count":   int64(8),
		"list":    []any{"x", "y"},
		"mapped":  map[string]any{"a": int64(1)},
		"n":       nil,
		"workers": int64(5),
		"cpu":     map[string]any{"skipped": true, "skip_reason": "condition", "changed": false, "failed": false},
	}
	tests := []struct {
		name string
		expr string
		want any
	}{
		{name: "native bool literal", expr: "{{ true }}", want: true},
		{name: "native int literal", expr: "{{ 8 }}", want: int64(8)},
		{name: "int field reference", expr: "{{ .count }}", want: int64(8)},
		{name: "list field reference, nested container preserved", expr: "{{ .list }}", want: []any{"x", "y"}},
		{name: "whole-context dot", expr: "{{ . }}", want: vars},
		{name: "plain text", expr: "true", want: "true"},
		{name: "octal", expr: "{{ 0755 }}", want: int64(493)},
		{name: "float", expr: "{{ 8.0 }}", want: float64(8)},
		// A literal that looks like a template must not be evaluated again.
		{name: "embedded template", expr: `{{ "{{ .not_a_var }}" }}`, want: "{{ .not_a_var }}"},
		{name: "mixed text", expr: "Workers: {{ .workers }}", want: "Workers: 5"},
		{name: "present field on a skipped result", expr: "{{ .cpu.skipped }}", want: true},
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

func TestResolveErrors(t *testing.T) {
	t.Run("present null", func(t *testing.T) {
		vars := map[string]any{"present": nil}

		got, err := Resolve("{{ .present }}", vars)

		if err != nil || got != nil {
			t.Errorf("Resolve(present null) = %#v, %v, want nil, nil", got, err)
		}
	})

	undefined_paths := []struct {
		name string
		expr string
		vars map[string]any
		path string
	}{
		{
			name: "undefined nested path",
			expr: "{{ .gear_facts.missing }}",
			vars: map[string]any{"gear_facts": map[string]any{"os_type": "linux"}},
			path: "gear_facts.missing",
		},
		{name: "undefined root", expr: "{{ .cpu.out }}", vars: map[string]any{}, path: "cpu"},
		{
			name: "typo on a skipped result",
			expr: "{{ .cpu.typo }}",
			vars: map[string]any{"cpu": map[string]any{"skipped": true, "skip_reason": "condition"}},
			path: "cpu.typo",
		},
	}
	for _, tc := range undefined_paths {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Resolve(tc.expr, tc.vars)

			var undefined *UndefinedPathError
			if !errors.As(err, &undefined) {
				t.Fatalf("Resolve(%q): got %T %v, want *UndefinedPathError", tc.expr, err, err)
			}
			if undefined.Path != tc.path {
				t.Errorf("Resolve(%q): Path = %q, want %q", tc.expr, undefined.Path, tc.path)
			}
		})
	}

	t.Run("skipped output", func(t *testing.T) {
		vars := map[string]any{
			"cpu": map[string]any{"skipped": true, "skip_reason": "condition", "changed": false, "failed": false},
		}

		_, err := Resolve("{{ .cpu.out }}", vars)

		var unavailable *UnavailableSkippedFieldError
		if !errors.As(err, &unavailable) {
			t.Fatalf("Resolve(.cpu.out): got %T %v, want *UnavailableSkippedFieldError", err, err)
		}
		if unavailable.Path != "cpu.out" {
			t.Errorf("Path = %q, want %q", unavailable.Path, "cpu.out")
		}
	})

	t.Run("lookup on a scalar", func(t *testing.T) {
		vars := map[string]any{"hostname": "web01"}

		_, err := Resolve("{{ .hostname.arch }}", vars)

		var undefined *UndefinedPathError
		if err == nil || errors.As(err, &undefined) {
			t.Errorf("Resolve(.hostname.arch) = %T %v, want a type mismatch error distinct from a missing path", err, err)
		}
	})

	t.Run("incompatible comparison", func(t *testing.T) {
		expr := `{{ eq 1 "1" }}`

		_, err := Resolve(expr, nil)

		var incompatible *IncompatibleComparisonError
		if !errors.As(err, &incompatible) {
			t.Errorf("Resolve(%q): got %T %v, want *IncompatibleComparisonError", expr, err, err)
		}
	})

	t.Run("variable assignment", func(t *testing.T) {
		expr := "{{ $x := 1 }}"

		_, err := Resolve(expr, nil)

		var disallowed *DisallowedConstructError
		if !errors.As(err, &disallowed) {
			t.Errorf("Resolve(%q): got %T %v, want *DisallowedConstructError", expr, err, err)
		}
	})
}

func TestResolveDefined(t *testing.T) {
	vars := map[string]any{"gear_facts": map[string]any{"os_release_minor": nil}}
	tests := []struct {
		name string
		expr string
		want bool
	}{
		{name: "null", expr: `{{ defined "gear_facts.os_release_minor" }}`, want: true},
		{name: "missing", expr: `{{ defined "gear_facts.missing" }}`, want: false},
		// "and" stops at the false guard, so the absent field is never read.
		{name: "guard", expr: `{{ and (defined "cpu") (eq .cpu.changed true) }}`, want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Resolve(tc.expr, vars)

			if err != nil {
				t.Fatalf("Resolve(%q): %v", tc.expr, err)
			}
			if got != tc.want {
				t.Errorf("Resolve(%q) = %#v, want %v", tc.expr, got, tc.want)
			}
		})
	}
}

func TestExpressionAgreement(t *testing.T) {
	vars := map[string]any{"results": []any{map[string]any{"out": "ok"}}, "ports": []any{80}, "password": nil}
	for _, expr := range []string{
		`eq (index .results 0).out "ok"`,
		`contains .ports 80`,
		`lt 9007199254740992 9007199254740993`,
		`ne 9007199254740992 9007199254740993`,
		`or false true .missing`,
		`eq 2 1 2`,
		`and (defined "password") (eq .password nil)`,
		`eq (int "008") (add 6 2)`,
		`eq (div (float 7) 2) 3.5`,
		`eq (string (bool "true")) "true"`,
		`eq (sub (mul 3 4) 2) (max 9 (min 11 10))`,
		`eq (mod 7 3) 1`,
		`eq (ceil 1.5) (floor 2.5)`,
		`eq (round -2.5) -3`,
		`eq (" a " | trim_start | upper | trim_end) "A"`,
		`eq (" A " | trim | lower) "a"`,
		`eq (join (split "web-db" "-") ",") "web,db"`,
		`eq (replace "web-db" "-" ".") "web.db"`,
		`and (starts_with "web-db" "web") (ends_with "web-db" "db")`,
		`eq (len .ports) 1`,
	} {
		t.Run(expr, func(t *testing.T) {
			text := "{{ " + expr + " }}"

			resolved, resolve_err := Resolve(text, vars)
			rendered, render_err := Render(text, vars)
			evaluated := evalCondition(t, expr, vars)

			if resolve_err != nil || resolved != true {
				t.Errorf("Resolve(%q) = %v, %v, want true", expr, resolved, resolve_err)
			}
			if render_err != nil || rendered != "true" {
				t.Errorf("Render(%q) = %v, %v, want true", expr, rendered, render_err)
			}
			if !evaluated {
				t.Errorf("Eval(%q) = false, want true", expr)
			}
		})
	}
}

func TestResolveRejectsUnapprovedFunctions(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		function string
	}{
		{name: "in text", text: `prefix {{ printf "%d" 1 }}`, function: "printf"},
		{name: "skipped branch", text: `{{ or true (call .f) }}`, function: "call"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			want := fmt.Sprintf("function %q not defined", tc.function)

			_, resolve_err := Resolve(tc.text, nil)
			_, render_err := Render(tc.text, nil)

			if resolve_err == nil || !strings.Contains(resolve_err.Error(), want) {
				t.Errorf("Resolve(%q) error = %v, want it to contain %q", tc.text, resolve_err, want)
			}
			if render_err == nil || !strings.Contains(render_err.Error(), want) {
				t.Errorf("Render(%q) error = %v, want it to contain %q", tc.text, render_err, want)
			}
		})
	}
}
