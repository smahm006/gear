package expression

import (
	"slices"
	"testing"
)

func TestSetOperations(t *testing.T) {
	a := NewSet("b", "a", "a", "c")
	b := NewSet("b", "d")

	t.Run("union", func(t *testing.T) {
		if !slices.Equal(a, Set{"a", "b", "c"}) {
			t.Fatalf("NewSet = %v, want [a b c]", a)
		}

		// Repeated so that unstable ordering cannot pass by chance.
		for i := range 100 {
			if got := a.Union(b); !slices.Equal(got, Set{"a", "b", "c", "d"}) {
				t.Fatalf("run %d: Union = %v, want [a b c d]", i, got)
			}
		}
	})

	t.Run("intersection", func(t *testing.T) {
		got := a.Intersect(b)

		if !slices.Equal(got, Set{"b"}) {
			t.Errorf("Intersect = %v, want [b]", got)
		}
	})

	t.Run("difference", func(t *testing.T) {
		got := a.Diff(b)

		if !slices.Equal(got, Set{"a", "c"}) {
			t.Errorf("Diff = %v, want [a c]", got)
		}
	})
}
