package templatex

import (
	"errors"
	"math"
	"testing"
)

func TestNumericConversionsTyped(t *testing.T) {
	vars := map[string]interface{}{
		"workers": "8",
		"ratio":   "3.5",
		"flag":    "true",
		"cpu":     int64(4),
		"load":    float64(2.5),
	}
	tests := []struct {
		name string
		expr string
		want any
	}{
		{name: "int from decimal string", expr: `{{ int .workers }}`, want: int64(8)},
		{name: "int truncates float toward zero, positive", expr: `{{ int 3.9 }}`, want: int64(3)},
		{name: "int truncates float toward zero, negative", expr: `{{ int -3.9 }}`, want: int64(-3)},
		{name: "int passes through an int", expr: `{{ int .cpu }}`, want: int64(4)},
		{name: "float from string", expr: `{{ float .ratio }}`, want: 3.5},
		{name: "float from int", expr: `{{ float .cpu }}`, want: 4.0},
		{name: "bool from true text", expr: `{{ bool .flag }}`, want: true},
		{name: "bool from false text", expr: `{{ bool "false" }}`, want: false},
		{name: "bool passes through a bool", expr: `{{ bool true }}`, want: true},
		{name: "string from int", expr: `{{ string .cpu }}`, want: "4"},
		{name: "string from float", expr: `{{ string .load }}`, want: "2.5"},
		{name: "string from bool", expr: `{{ string true }}`, want: "true"},
		{name: "string passes through a string", expr: `{{ string "x" }}`, want: "x"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Resolve(tc.expr, vars)
			if err != nil {
				t.Fatalf("Resolve(%q): %v", tc.expr, err)
			}
			if got != tc.want {
				t.Errorf("Resolve(%q) = %#v (%T), want %#v (%T)", tc.expr, got, got, tc.want, tc.want)
			}
		})
	}
}

func TestNumericConversionsRejected(t *testing.T) {
	tests := []struct {
		name string
		expr string
	}{
		{name: "int rejects malformed text", expr: `{{ int "not-a-number" }}`},
		{name: "int rejects bool", expr: `{{ int true }}`},
		{name: "float rejects malformed text", expr: `{{ float "nope" }}`},
		{name: "float rejects NaN text", expr: `{{ float "NaN" }}`},
		{name: "float rejects Inf text", expr: `{{ float "Inf" }}`},
		{name: "bool rejects numeric text", expr: `{{ bool "1" }}`},
		{name: "bool rejects capitalized text", expr: `{{ bool "True" }}`},
		{name: "bool rejects a number", expr: `{{ bool 1 }}`},
		{name: "string rejects nil", expr: `{{ string .missing }}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			vars := map[string]interface{}{"missing": nil}
			_, err := Resolve(tc.expr, vars)
			if err == nil {
				t.Fatalf("Resolve(%q): expected an error, got none", tc.expr)
			}
		})
	}
}

func TestArithmeticTyped(t *testing.T) {
	vars := map[string]interface{}{
		"cpu_count": int64(8),
		"half":      float64(0.5),
	}
	tests := []struct {
		name string
		expr string
		want any
	}{
		{name: "int add stays int", expr: `{{ add 2 3 }}`, want: int64(5)},
		{name: "mixed add promotes to float", expr: `{{ add 2 2.5 }}`, want: 4.5},
		{name: "int sub stays int", expr: `{{ sub 5 3 }}`, want: int64(2)},
		{name: "int mul stays int", expr: `{{ mul 4 3 }}`, want: int64(12)},
		{name: "int div truncates toward zero, positive", expr: `{{ div 7 2 }}`, want: int64(3)},
		{name: "int div truncates toward zero, negative", expr: `{{ div -7 2 }}`, want: int64(-3)},
		{name: "explicit float div keeps the fraction", expr: `{{ div (float 7) 2 }}`, want: 3.5},
		{name: "int mod is the integer remainder", expr: `{{ mod 7 2 }}`, want: int64(1)},
		{name: "negative int mod", expr: `{{ mod -7 2 }}`, want: int64(-1)},
		{name: "min of two ints", expr: `{{ min 5 2 }}`, want: int64(2)},
		{name: "max of two ints", expr: `{{ max 5 2 }}`, want: int64(5)},
		{name: "min mixed promotes to float", expr: `{{ min 5 .half }}`, want: 0.5},
		{name: "ceil of a float", expr: `{{ ceil 2.1 }}`, want: int64(3)},
		{name: "ceil of a negative float", expr: `{{ ceil -2.9 }}`, want: int64(-2)},
		{name: "floor of a float", expr: `{{ floor 2.9 }}`, want: int64(2)},
		{name: "floor of a negative float", expr: `{{ floor -2.1 }}`, want: int64(-3)},
		{name: "round ties away from zero, positive", expr: `{{ round 2.5 }}`, want: int64(3)},
		{name: "round ties away from zero, negative", expr: `{{ round -2.5 }}`, want: int64(-3)},
		{name: "ceil of an int passes through", expr: `{{ ceil 5 }}`, want: int64(5)},
		{name: "nested worker count, typed", expr: `{{ max 2 (min .cpu_count 16) }}`, want: int64(8)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Resolve(tc.expr, vars)
			if err != nil {
				t.Fatalf("Resolve(%q): %v", tc.expr, err)
			}
			if got != tc.want {
				t.Errorf("Resolve(%q) = %#v (%T), want %#v (%T)", tc.expr, got, got, tc.want, tc.want)
			}
		})
	}
}

func TestArithmeticTextual(t *testing.T) {
	vars := map[string]interface{}{"cpu_count": int64(8)}
	tests := []struct {
		name string
		expr string
		want string
	}{
		{name: "int arithmetic in display text", expr: "Workers: {{ add 2 3 }}", want: "Workers: 5"},
		{name: "nested worker count, textual", expr: "Workers: {{ max 2 (min .cpu_count 16) }}", want: "Workers: 8"},
		{name: "float division in display text", expr: "Ratio: {{ div (float 7) 2 }}", want: "Ratio: 3.5"},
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

func TestArithmeticInConditions(t *testing.T) {
	vars := map[string]interface{}{"cpu_count": int64(8)}
	if !evalCondition(t, "eq (add 2 3) 5", vars) {
		t.Error(`eq (add 2 3) 5 should be true`)
	}
	if !evalCondition(t, "ge (max 2 (min .cpu_count 16)) 4", vars) {
		t.Error("nested worker-count condition should be true")
	}
}

func TestArithmeticRejectsInvalidOperands(t *testing.T) {
	vars := map[string]interface{}{}
	tests := []struct {
		name string
		expr string
	}{
		{name: "implicit string arithmetic", expr: `{{ add "2" 3 }}`},
		{name: "div by zero, int", expr: `{{ div 1 0 }}`},
		{name: "div by zero, float", expr: `{{ div 1.0 0 }}`},
		{name: "mod by zero", expr: `{{ mod 1 0 }}`},
		{name: "mod rejects float operand", expr: `{{ mod 1.5 2 }}`},
		{name: "mod rejects float divisor", expr: `{{ mod 1 2.5 }}`},
		{name: "add overflows int64", expr: `{{ add 9223372036854775807 1 }}`},
		{name: "sub overflows int64", expr: `{{ sub -9223372036854775808 1 }}`},
		{name: "mul overflows int64", expr: `{{ mul 9223372036854775807 2 }}`},
		{name: "div overflows int64", expr: `{{ div -9223372036854775808 -1 }}`},
		{name: "ceil overflows int64", expr: `{{ ceil 1e300 }}`},
		{name: "round of a non-finite value", expr: `{{ round (div (float 1) (float 0)) }}`},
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

func TestArithmeticErrorTypes(t *testing.T) {
	_, err := Resolve(`{{ add 9223372036854775807 1 }}`, map[string]interface{}{})
	var arith_err *ArithmeticError
	if !errors.As(err, &arith_err) {
		t.Fatalf("Resolve: got %T %v, want *ArithmeticError", err, err)
	}

	_, err = Resolve(`{{ int "nope" }}`, map[string]interface{}{})
	var conv_err *ConversionError
	if !errors.As(err, &conv_err) {
		t.Fatalf("Resolve: got %T %v, want *ConversionError", err, err)
	}
}

func TestNumericLimitsAcrossContexts(t *testing.T) {
	vars := map[string]any{"inf": math.Inf(1), "nan": math.NaN()}
	for _, expr := range []string{"mul 1e308 2", "add 1e308 1e308", "sub -1e308 1e308", "float .inf", "min .inf 1", "string .nan", "int 9223372036854775808.0", "ceil 9223372036854775808.0"} {
		t.Run(expr, func(t *testing.T) {
			text := "{{ " + expr + " }}"
			if got, err := Resolve(text, vars); err == nil {
				t.Errorf("Resolve(%q) = %v, want error", expr, got)
			}
			if got, err := Render(text, vars); err == nil {
				t.Errorf("Render(%q) = %v, want error", expr, got)
			}
			cond, err := ParseCondition("eq (" + expr + ") 1")
			if err != nil {
				t.Fatal(err)
			}
			if got, err := cond.Eval(vars); err == nil {
				t.Errorf("Eval(%q) = %v, want error", expr, got)
			}
		})
	}
}
