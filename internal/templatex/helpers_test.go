package templatex

import "testing"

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
