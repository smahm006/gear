package expression

import (
	"errors"
	"reflect"
	"testing"
)

// fakeResolver resolves idents against a fixed universe and membership map,
// so grammar tests do not depend on any real consumer.
type fakeResolver struct {
	universe Set
	members  map[string]Set
}

func (r *fakeResolver) Resolve(name string) (Set, error) {
	if set, ok := r.members[name]; ok {
		return set, nil
	}
	return nil, &UnknownNameError{Name: name}
}

func (r *fakeResolver) All() (Set, error) {
	return r.universe, nil
}

func newFakeResolver() *fakeResolver {
	return &fakeResolver{
		universe: NewSet("a", "b", "c", "d"),
		members: map[string]Set{
			"a":     NewSet("a"),
			"b":     NewSet("b"),
			"c":     NewSet("c"),
			"d":     NewSet("d"),
			"ab":    NewSet("a", "b"),
			"empty": NewSet(),
		},
	}
}

func evalExpr(t *testing.T, expr string, r Resolver) Set {
	t.Helper()
	node, err := Parse(expr)
	if err != nil {
		t.Fatalf("Parse(%q): %v", expr, err)
	}
	set, err := Eval(node, r)
	if err != nil {
		t.Fatalf("Eval(%q): %v", expr, err)
	}
	return set
}

func TestGrammar(t *testing.T) {
	tests := []struct {
		name string
		expr string
		want Set
	}{
		{name: "single ident", expr: "a", want: NewSet("a")},
		{name: "or", expr: "a OR b", want: NewSet("a", "b")},
		{name: "and", expr: "ab AND b", want: NewSet("b")},
		{name: "not", expr: "NOT a", want: NewSet("b", "c", "d")},
		{name: "double negation", expr: "NOT NOT a", want: NewSet("a")},
		{name: "not binds tighter than and", expr: "NOT a AND ab", want: NewSet("b")},
		{name: "and binds tighter than or", expr: "a OR b AND empty", want: NewSet("a")},
		{name: "parens override precedence", expr: "(a OR b) AND empty", want: NewSet()},
		{name: "parens around or", expr: "NOT (a OR b)", want: NewSet("c", "d")},
		{name: "nested parens", expr: "((a))", want: NewSet("a")},
		{name: "empty intersection is empty not error", expr: "a AND empty", want: NewSet()},
		{name: "empty union", expr: "empty OR empty", want: NewSet()},
		{name: "leading not with whitespace", expr: "  NOT   a  ", want: NewSet("b", "c", "d")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := evalExpr(t, tc.expr, newFakeResolver())
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Eval(%q) = %v, want %v", tc.expr, got, tc.want)
			}
		})
	}
}

func TestUnknownNameIsError(t *testing.T) {
	r := newFakeResolver()
	node, err := Parse("nope")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	_, err = Eval(node, r)
	if err == nil {
		t.Fatal("expected an error for an unknown name")
	}
	var unknown *UnknownNameError
	if !errors.As(err, &unknown) {
		t.Fatalf("expected *UnknownNameError, got %T: %v", err, err)
	}
	if unknown.Name != "nope" {
		t.Errorf("Name = %q, want %q", unknown.Name, "nope")
	}
}

func TestUnknownNameInsideCompoundExpression(t *testing.T) {
	// A typo must still surface even buried inside AND/OR/NOT - it must not
	// be silently swallowed as "matched nothing".
	for _, expr := range []string{"nope AND a", "a OR nope", "NOT nope"} {
		node, err := Parse(expr)
		if err != nil {
			t.Fatalf("Parse(%q): %v", expr, err)
		}
		if _, err := Eval(node, newFakeResolver()); err == nil {
			t.Errorf("Eval(%q): expected an error, got none", expr)
		}
	}
}

func TestSyntaxErrors(t *testing.T) {
	tests := []string{
		"",
		"AND a",
		"a AND",
		"(a",
		"a)",
		"a b",
		"()",
	}
	for _, expr := range tests {
		if _, err := Parse(expr); err == nil {
			t.Errorf("Parse(%q): expected a syntax error, got none", expr)
		}
	}
}

func TestDeterministicOrdering(t *testing.T) {
	r := newFakeResolver()
	node, err := Parse("a OR b OR c OR d")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	var first Set
	for i := 0; i < 100; i++ {
		got, err := Eval(node, r)
		if err != nil {
			t.Fatalf("Eval: %v", err)
		}
		if i == 0 {
			first = got
			continue
		}
		if !reflect.DeepEqual(first, got) {
			t.Fatalf("run %d: Eval returned %v, want %v (same as run 0)", i, got, first)
		}
	}
	want := NewSet("a", "b", "c", "d")
	if !reflect.DeepEqual(first, want) {
		t.Fatalf("Eval = %v, want %v", first, want)
	}
}

func TestSetOperations(t *testing.T) {
	a := NewSet("b", "a", "a", "c")
	if !reflect.DeepEqual(a, Set{"a", "b", "c"}) {
		t.Fatalf("NewSet dedup/sort = %v", a)
	}

	b := NewSet("b", "d")
	if got := a.Union(b); !reflect.DeepEqual(got, Set{"a", "b", "c", "d"}) {
		t.Errorf("Union = %v", got)
	}
	if got := a.Intersect(b); !reflect.DeepEqual(got, Set{"b"}) {
		t.Errorf("Intersect = %v", got)
	}
	if got := a.Diff(b); !reflect.DeepEqual(got, Set{"a", "c"}) {
		t.Errorf("Diff = %v", got)
	}
}
