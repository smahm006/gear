package templatex

import (
	"errors"
	"testing"
)

func TestConditionEval(t *testing.T) {
	vars := map[string]interface{}{
		"present": "hello",
		"list":    []interface{}{"x", "y"},
	}
	tests := []struct {
		name string
		expr string
		want bool
	}{
		{name: "eq 1 1", expr: "eq 1 1", want: true},
		{name: "eq 1 2", expr: "eq 1 2", want: false},
		{name: "ne 1 2", expr: "ne 1 2", want: true},
		{name: "lt 1 2", expr: "lt 1 2", want: true},
		{name: "le 2 2", expr: "le 2 2", want: true},
		{name: "gt 2 1", expr: "gt 2 1", want: true},
		{name: "ge 2 2", expr: "ge 2 2", want: true},
		{name: "and true true", expr: "and true true", want: true},
		{name: "and true false", expr: "and true false", want: false},
		{name: "or false true", expr: "or false true", want: true},
		{name: "not false", expr: "not (eq 1 2)", want: true},
		{name: `defined "present"`, expr: `defined "present"`, want: true},
		{name: `defined "missing"`, expr: `defined "missing"`, want: false},
		{name: `contains "hello" "nope"`, expr: `contains "hello" "nope"`, want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := evalCondition(t, tc.expr, vars); got != tc.want {
				t.Errorf("Eval(%q) = %v, want %v", tc.expr, got, tc.want)
			}
		})
	}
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

func TestConditionUndefinedVariableErrors(t *testing.T) {
	cond, err := ParseCondition(`eq .missing "x"`)
	if err != nil {
		t.Fatalf("ParseCondition: %v", err)
	}
	if _, err := cond.Eval(map[string]interface{}{"present": "y"}); err == nil {
		t.Fatal("expected an error for an undefined variable, got none")
	}
}

func TestConditionShortCircuitGuardAvoidsAbsentField(t *testing.T) {
	cond, err := ParseCondition(`and (defined "cpu") (eq .cpu.changed true)`)
	if err != nil {
		t.Fatalf("ParseCondition: %v", err)
	}
	got, err := cond.Eval(map[string]interface{}{})
	if err != nil {
		t.Fatalf("Eval: %v", err)
	}
	if got {
		t.Errorf("Eval = true, want false")
	}
}

func TestConditionNonBooleanResultErrors(t *testing.T) {
	cond, err := ParseCondition(`.s`)
	if err != nil {
		t.Fatalf("ParseCondition: %v", err)
	}
	_, err = cond.Eval(map[string]interface{}{"s": "hello"})
	if err == nil {
		t.Fatal("expected an error for a non-boolean result, got none")
	}
	var nonBool *NonBooleanResultError
	if !errors.As(err, &nonBool) {
		t.Fatalf("got %T %v, want *NonBooleanResultError", err, err)
	}
	if nonBool.Result != "hello" {
		t.Errorf("Result = %q, want %q", nonBool.Result, "hello")
	}
}
