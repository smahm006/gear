//go:build integration

package integration_test

import (
	"slices"
	"testing"
)

// TestImmediateHandlersAndRoleIsolation records, on each source, that every
// subscriber finishes before the next task, that each role invocation
// reaches only its own private handler and that unchanged tasks notify
// nobody. A delegated handler still delivers for the originating source.
func TestImmediateHandlersAndRoleIsolation(t *testing.T) {
	forBothOrdersShared(t, func(t *testing.T, c coordination) {
		c.run(t, "testdata/handlers.yml")
		want := []string{
			"task a", "private a", "imported", "inline", "after a",
			"task b", "private b", "imported", "inline", "after b",
			"post", "imported", "inline",
		}
		for _, host := range sources {
			if got := c.lines(t, host, "log"); !slices.Equal(got, want) {
				t.Errorf("%s log = %q, want %q", host, got, want)
			}
		}
		handled := c.lines(t, shared, "handled")
		slices.Sort(handled)
		each := func(host string) []string { return slices.Repeat([]string{host + " " + shared}, 3) }
		if want := append(each("web01"), each("web02")...); !slices.Equal(handled, want) {
			t.Errorf("delegated handler = %q, want %q", handled, want)
		}
	})
}
