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
			resolver := newResolverFake()

			got := evalExpr(t, tc.expr, resolver)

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

func TestParseSyntaxErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		expr string
		pos  int
	}{
		{name: "empty", expr: "", pos: 0},
		{name: "AND a", expr: "AND a", pos: 0},
		{name: "a AND", expr: "a AND", pos: 5},
		{name: "(a", expr: "(a", pos: 2},
		{name: "a)", expr: "a)", pos: 1},
		{name: "a b", expr: "a b", pos: 2},
		{name: "()", expr: "()", pos: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			expr := tc.expr

			_, err := Parse(expr)

			var syntax *SyntaxError
			if !errors.As(err, &syntax) {
				t.Fatalf("Parse(%q) error = %v, want *SyntaxError", expr, err)
			}
			if syntax.Pos != tc.pos {
				t.Errorf("Parse(%q) position = %d, want %d", expr, syntax.Pos, tc.pos)
			}
		})
	}
}

func TestSetOperations(t *testing.T) {
	a := NewSet("b", "a", "a", "c")
	b := NewSet("b", "d")

	t.Run("union", func(t *testing.T) {
		if !reflect.DeepEqual(a, Set{"a", "b", "c"}) {
			t.Fatalf("NewSet dedup/sort = %v", a)
		}

		// Repeated so that unstable ordering cannot pass by chance.
		for i := range 100 {
			if got := a.Union(b); !reflect.DeepEqual(got, Set{"a", "b", "c", "d"}) {
				t.Fatalf("run %d: Union = %v", i, got)
			}
		}
	})

	t.Run("intersection", func(t *testing.T) {
		got := a.Intersect(b)

		if !reflect.DeepEqual(got, Set{"b"}) {
			t.Errorf("Intersect = %v", got)
		}
	})

	t.Run("difference", func(t *testing.T) {
		got := a.Diff(b)

		if !reflect.DeepEqual(got, Set{"a", "c"}) {
			t.Errorf("Diff = %v", got)
		}
	})
}
