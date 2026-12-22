package templar

import (
	"errors"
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
		{"int from decimal string", `{{ int .workers }}`, int64(8)},
		{"int truncates float toward zero, positive", `{{ int 3.9 }}`, int64(3)},
		{"int truncates float toward zero, negative", `{{ int -3.9 }}`, int64(-3)},
		{"int passes through an int", `{{ int .cpu }}`, int64(4)},
		{"float from string", `{{ float .ratio }}`, 3.5},
		{"float from int", `{{ float .cpu }}`, 4.0},
		{"bool from true text", `{{ bool .flag }}`, true},
		{"bool from false text", `{{ bool "false" }}`, false},
		{"bool passes through a bool", `{{ bool true }}`, true},
		{"string from int", `{{ string .cpu }}`, "4"},
		{"string from float", `{{ string .load }}`, "2.5"},
		{"string from bool", `{{ string true }}`, "true"},
		{"string passes through a string", `{{ string "x" }}`, "x"},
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
		{"int rejects malformed text", `{{ int "not-a-number" }}`},
		{"int rejects bool", `{{ int true }}`},
		{"float rejects malformed text", `{{ float "nope" }}`},
		{"float rejects NaN text", `{{ float "NaN" }}`},
		{"float rejects Inf text", `{{ float "Inf" }}`},
		{"bool rejects numeric text", `{{ bool "1" }}`},
		{"bool rejects capitalized text", `{{ bool "True" }}`},
		{"bool rejects a number", `{{ bool 1 }}`},
		{"string rejects nil", `{{ string .missing }}`},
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
		{"int add stays int", `{{ add 2 3 }}`, int64(5)},
		{"mixed add promotes to float", `{{ add 2 2.5 }}`, 4.5},
		{"int sub stays int", `{{ sub 5 3 }}`, int64(2)},
		{"int mul stays int", `{{ mul 4 3 }}`, int64(12)},
		{"int div truncates toward zero, positive", `{{ div 7 2 }}`, int64(3)},
		{"int div truncates toward zero, negative", `{{ div -7 2 }}`, int64(-3)},
		{"explicit float div keeps the fraction", `{{ div (float 7) 2 }}`, 3.5},
		{"int mod is the integer remainder", `{{ mod 7 2 }}`, int64(1)},
		{"negative int mod", `{{ mod -7 2 }}`, int64(-1)},
		{"min of two ints", `{{ min 5 2 }}`, int64(2)},
		{"max of two ints", `{{ max 5 2 }}`, int64(5)},
		{"min mixed promotes to float", `{{ min 5 .half }}`, 0.5},
		{"ceil of a float", `{{ ceil 2.1 }}`, int64(3)},
		{"ceil of a negative float", `{{ ceil -2.9 }}`, int64(-2)},
		{"floor of a float", `{{ floor 2.9 }}`, int64(2)},
		{"floor of a negative float", `{{ floor -2.1 }}`, int64(-3)},
		{"round ties away from zero, positive", `{{ round 2.5 }}`, int64(3)},
		{"round ties away from zero, negative", `{{ round -2.5 }}`, int64(-3)},
		{"ceil of an int passes through", `{{ ceil 5 }}`, int64(5)},
		{"nested worker count, typed", `{{ max 2 (min .cpu_count 16) }}`, int64(8)},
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
		{"int arithmetic in display text", "Workers: {{ add 2 3 }}", "Workers: 5"},
		{"nested worker count, textual", "Workers: {{ max 2 (min .cpu_count 16) }}", "Workers: 8"},
		{"float division in display text", "Ratio: {{ div (float 7) 2 }}", "Ratio: 3.5"},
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
		t.Error(`eq (add 2 3) 5" should be true`)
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
		{"implicit string arithmetic", `{{ add "2" 3 }}`},
		{"div by zero, int", `{{ div 1 0 }}`},
		{"div by zero, float", `{{ div 1.0 0 }}`},
		{"mod by zero", `{{ mod 1 0 }}`},
		{"mod rejects float operand", `{{ mod 1.5 2 }}`},
		{"mod rejects float divisor", `{{ mod 1 2.5 }}`},
		{"add overflows int64", `{{ add 9223372036854775807 1 }}`},
		{"sub overflows int64", `{{ sub -9223372036854775808 1 }}`},
		{"mul overflows int64", `{{ mul 9223372036854775807 2 }}`},
		{"div overflows int64", `{{ div -9223372036854775808 -1 }}`},
		{"ceil overflows int64", `{{ ceil 1e300 }}`},
		{"round of a non-finite value", `{{ round (div (float 1) (float 0)) }}`},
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
	var arithErr *ArithmeticError
	if !errors.As(err, &arithErr) {
		t.Fatalf("Resolve: got %T %v, want *ArithmeticError", err, err)
	}

	_, err = Resolve(`{{ int "nope" }}`, map[string]interface{}{})
	var convErr *ConversionError
	if !errors.As(err, &convErr) {
		t.Fatalf("Resolve: got %T %v, want *ConversionError", err, err)
	}
}
