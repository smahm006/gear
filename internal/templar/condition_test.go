package templar

import (
	"errors"
	"testing"
)

func evalCondition(t *testing.T, expr string, vars map[string]interface{}) bool {
	t.Helper()
	cond, err := ParseCondition(expr)
	if err != nil {
		t.Fatalf("ParseCondition(%q): %v", expr, err)
	}
	got, err := cond.Eval(vars)
	if err != nil {
		t.Fatalf("Eval(%q): %v", expr, err)
	}
	return got
}

func TestWhitelistedFunctions(t *testing.T) {
	vars := map[string]interface{}{
		"present": "hello",
		"list":    []interface{}{"x", "y"},
	}
	tests := []struct {
		expr string
		want bool
	}{
		{expr: "eq 1 1", want: true},
		{expr: "eq 1 2", want: false},
		{expr: "ne 1 2", want: true},
		{expr: "lt 1 2", want: true},
		{expr: "le 2 2", want: true},
		{expr: "gt 2 1", want: true},
		{expr: "ge 2 2", want: true},
		{expr: "and true true", want: true},
		{expr: "and true false", want: false},
		{expr: "or false true", want: true},
		{expr: "not false", want: true},
		{expr: `defined "present"`, want: true},
		{expr: `defined "missing"`, want: false},
		{expr: `contains "hello" "ell"`, want: true},
		{expr: `contains "hello" "nope"`, want: false},
		{expr: `contains .list "x"`, want: true},
		{expr: `contains .list "z"`, want: false},
	}
	for _, tc := range tests {
		t.Run(tc.expr, func(t *testing.T) {
			if got := evalCondition(t, tc.expr, vars); got != tc.want {
				t.Errorf("Eval(%q) = %v, want %v", tc.expr, got, tc.want)
			}
		})
	}
}

func TestRejectedFunctions(t *testing.T) {
	tests := []struct {
		expr string
		want string
	}{
		{expr: "call .f 1", want: "call"},
		{expr: `printf "%d" 1`, want: "printf"},
		{expr: "print 1", want: "print"},
		{expr: "println 1", want: "println"},
		{expr: "index .list 0", want: "index"},
		{expr: "slice .list 0 1", want: "slice"},
		{expr: "len .list", want: "len"},
		{expr: "html .s", want: "html"},
		{expr: "js .s", want: "js"},
		{expr: "urlquery .s", want: "urlquery"},
	}
	for _, tc := range tests {
		t.Run(tc.expr, func(t *testing.T) {
			_, err := ParseCondition(tc.expr)
			if err == nil {
				t.Fatalf("ParseCondition(%q): expected an error, got none", tc.expr)
			}
			var disallowed *DisallowedFunctionError
			if !errors.As(err, &disallowed) {
				t.Fatalf("ParseCondition(%q): got %T %v, want *DisallowedFunctionError", tc.expr, err, err)
			}
			if disallowed.Name != tc.want {
				t.Errorf("ParseCondition(%q): Name = %q, want %q", tc.expr, disallowed.Name, tc.want)
			}
		})
	}
}

func TestRejectedConstructs(t *testing.T) {
	tests := []struct {
		expr string
		want string
	}{
		{expr: "range .list", want: "range"},
		{expr: "if eq 1 1", want: "if"},
		{expr: "with .list", want: "with"},
		{expr: `define "x"`, want: "define"},
		{expr: `template "x"`, want: "template"},
		{expr: "$x := 1", want: "variable assignment"},
	}
	for _, tc := range tests {
		t.Run(tc.expr, func(t *testing.T) {
			_, err := ParseCondition(tc.expr)
			if err == nil {
				t.Fatalf("ParseCondition(%q): expected an error, got none", tc.expr)
			}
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

func TestConditionValidatesAtParseNotEval(t *testing.T) {
	// A malformed condition must fail in ParseCondition itself, before any
	// vars are ever supplied - callers validate playbooks at load time.
	if _, err := ParseCondition("len .x"); err == nil {
		t.Fatal("expected ParseCondition to reject a disallowed function")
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
	// and/or must stay genuine text/template builtins so their short-circuit
	// evaluation survives Eval binding defined/contains - overriding them
	// with a FuncMap entry of the same name would evaluate both operands
	// unconditionally and break this guard.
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
