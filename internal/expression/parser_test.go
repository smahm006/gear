package expression

import (
	"errors"
	"testing"
)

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
