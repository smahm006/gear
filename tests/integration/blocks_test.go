//go:build integration

package integration_test

import (
	"maps"
	"slices"
	"testing"
)

// TestBarriersAndDivergentLoops proves the scheduling boundaries of D34.
// Task order holds web02 at nested block children, immediate handlers and
// whole loops until web01 finishes; host order lets web02 overtake. The
// sources loop over lists of different lengths.
func TestBarriersAndDivergentLoops(t *testing.T) {
	forBothOrdersShared(t, func(t *testing.T, c coordination) {
		got := c.run(t, "testdata/barriers.yml")
		want := "unseen"
		if c.order == "host" {
			want = "seen"
		}
		for _, name := range []string{"nested", "handler"} {
			if o := stdout(saved(t, got, "web01", "results", name)); o != want {
				t.Errorf("%s barrier: web01 %s web02's next step, want %s", name, o, want)
			}
		}
		// Only the first iteration can precede the signal; later ones see it
		// in either order once web02 has moved on, so check just the first.
		loop, _ := saved(t, got, "web01", "results", "loop")["results"].(map[string]any)
		if o := stdout(loop["a"]); o != want {
			t.Errorf("loop barrier: web01 %s web02's next step, want %s", o, want)
		}

		for host, units := range map[string][]string{"web01": {"a", "b", "c"}, "web02": {"z"}} {
			for _, name := range []string{"loop", "per_unit"} {
				results, _ := saved(t, got, host, "results", name)["results"].(map[string]any)
				if keys := slices.Sorted(maps.Keys(results)); !slices.Equal(keys, units) {
					t.Errorf("%s %s keys = %v, want %v", host, name, keys, units)
				}
			}
			if ran := c.lines(t, host, "units"); !slices.Equal(ran, units) {
				t.Errorf("%s ran units %v, want %v", host, ran, units)
			}
		}
	})
}
