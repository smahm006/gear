package expression

import "testing"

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
