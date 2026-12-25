package templatex

import (
	"errors"
	"testing"
)

func TestConditionEval(t *testing.T) {
	tests := []struct {
		name string
		expr string
		want bool
	}{
		{name: "eq 1 2", expr: "eq 1 2", want: false},
		{name: "le 2 2", expr: "le 2 2", want: true},
		{name: "gt 2 1", expr: "gt 2 1", want: true},
		{name: "ge 2 2", expr: "ge 2 2", want: true},
		{name: "and true false", expr: "and true false", want: false},
		{name: "not false", expr: "not (eq 1 2)", want: true},
		{name: `contains "hello" "nope"`, expr: `contains "hello" "nope"`, want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := evalCondition(t, tc.expr, nil)

			if got != tc.want {
				t.Errorf("Eval(%q) = %v, want %v", tc.expr, got, tc.want)
			}
		})
	}

	t.Run("string true", func(t *testing.T) {
		cond, err := ParseCondition(".value")
		if err != nil {
			t.Fatalf("ParseCondition: %v", err)
		}

		_, err = cond.Eval(map[string]any{"value": "true"})

		var non_bool *NonBooleanResultError
		if !errors.As(err, &non_bool) {
			t.Fatalf("Eval: got %T %v, want *NonBooleanResultError", err, err)
		}
		if non_bool.Result != "true" {
			t.Errorf("Result = %q, want %q", non_bool.Result, "true")
		}
	})
}

func TestParseConditionRejectsInvalidInput(t *testing.T) {
	t.Run("builtin function", func(t *testing.T) {
		expr := "call .f 1"

		_, err := ParseCondition(expr)

		var disallowed *DisallowedFunctionError
		if !errors.As(err, &disallowed) {
			t.Fatalf("ParseCondition(%q): got %T %v, want *DisallowedFunctionError", expr, err, err)
		}
		if disallowed.Name != "call" {
			t.Errorf("ParseCondition(%q): Name = %q, want %q", expr, disallowed.Name, "call")
		}
	})

	constructs := []struct {
		name string
		expr string
		want string
	}{
		{name: "range .list", expr: "range .list", want: "range"},
		{name: "if eq 1 1", expr: "if eq 1 1", want: "if"},
		{name: "with .list", expr: "with .list", want: "with"},
		{name: `define "x"`, expr: `define "x"`, want: "define"},
		{name: `template "x"`, expr: `template "x"`, want: "template"},
		{name: "$x := 1", expr: "$x := 1", want: "variable assignment"},
		{name: "nested assignment", expr: `or true ($x := false)`, want: "variable assignment"},
	}
	for _, tc := range constructs {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseCondition(tc.expr)

			var disallowed *DisallowedConstructError
			if !errors.As(err, &disallowed) {
				t.Fatalf("ParseCondition(%q): got %T %v, want *DisallowedConstructError", tc.expr, err, err)
			}
			if disallowed.Construct != tc.want {
				t.Errorf("ParseCondition(%q): Construct = %q, want %q", tc.expr, disallowed.Construct, tc.want)
			}
		})
	}
}
