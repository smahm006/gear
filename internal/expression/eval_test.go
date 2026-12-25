package expression

import (
	"errors"
	"reflect"
	"testing"
)

func TestEval(t *testing.T) {
	for _, tc := range []struct {
		name string
		expr string
		want Set
	}{
		{name: "double negation", expr: "NOT NOT a", want: NewSet("a")},
		{name: "not binds tighter than and", expr: "NOT a AND ab", want: NewSet("b")},
		{name: "and binds tighter than or", expr: "a OR b AND empty", want: NewSet("a")},
		{name: "parens override precedence", expr: "(a OR b) AND empty", want: NewSet()},
		{name: "parens around or", expr: "NOT (a OR b)", want: NewSet("c", "d")},
		{name: "nested parens", expr: "((a))", want: NewSet("a")},
		{name: "empty union", expr: "empty OR empty", want: NewSet()},
		{name: "leading not with whitespace", expr: "  NOT   a  ", want: NewSet("b", "c", "d")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			node, err := Parse(tc.expr)
			if err != nil {
				t.Fatalf("Parse(%q): %v", tc.expr, err)
			}

			got, err := Eval(node, newResolverFake())

			if err != nil {
				t.Fatalf("Eval(%q): %v", tc.expr, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Eval(%q) = %v, want %v", tc.expr, got, tc.want)
			}
		})
	}

	// A typo must surface even when buried inside AND, OR or NOT.
	for _, tc := range []struct {
		name string
		expr string
	}{
		{name: "unknown name before and", expr: "nope AND a"},
		{name: "unknown name after or", expr: "a OR nope"},
		{name: "unknown name under not", expr: "NOT nope"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			node, err := Parse(tc.expr)
			if err != nil {
				t.Fatalf("Parse(%q): %v", tc.expr, err)
			}

			_, err = Eval(node, newResolverFake())

			var unknown *UnknownNameError
			if !errors.As(err, &unknown) {
				t.Fatalf("Eval(%q) error = %v, want *UnknownNameError", tc.expr, err)
			}
			if unknown.Name != "nope" {
				t.Errorf("Name = %q, want %q", unknown.Name, "nope")
			}
		})
	}
}
