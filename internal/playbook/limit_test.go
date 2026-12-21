package playbook

import (
	"errors"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/expression"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook/state"
)

// buildInventory makes a small inventory with two groups - web: {a, b},
// db: {c} - and a play scoped to just "web".
func buildInventory() (*inventory.Inventory, *Play) {
	inv := inventory.NewInventory()
	inv.Hosts["a"] = inventory.NewHost("a")
	inv.Hosts["b"] = inventory.NewHost("b")
	inv.Hosts["c"] = inventory.NewHost("c")
	inv.GroupHostsMembership.GroupToHosts["web"] = []string{"a", "b"}
	inv.GroupHostsMembership.GroupToHosts["db"] = []string{"c"}
	inv.GroupHostsMembership.HostsToGroup["a"] = []string{"web"}
	inv.GroupHostsMembership.HostsToGroup["b"] = []string{"web"}
	inv.GroupHostsMembership.HostsToGroup["c"] = []string{"db"}

	play := &Play{Name: "test", Groups: []string{"web"}}
	return inv, play
}

func runState(t *testing.T, inv *inventory.Inventory) *state.RunState {
	t.Helper()
	rs := state.NewRunState(&cli.Flags{}, &cli.Config{}, inv)
	t.Cleanup(rs.Stop)
	return rs
}

func TestLookupHostsGivenLimit(t *testing.T) {
	inv, play := buildInventory()
	st := runState(t, inv)

	tests := []struct {
		name  string
		limit string
		want  []string
	}{
		{name: "single host", limit: "a", want: []string{"a"}},
		{name: "group", limit: "web", want: []string{"a", "b"}},
		{name: "and narrows to intersection", limit: "web AND a", want: []string{"a"}},
		{name: "or union", limit: "a OR b", want: []string{"a", "b"}},
		{name: "bare negation stays in play", limit: "NOT a", want: []string{"b"}},
		{name: "not within play", limit: "web AND NOT a", want: []string{"b"}},
		{name: "group outside play is empty not error", limit: "web AND db", want: []string{}},
		{name: "host outside play is empty not error", limit: "web AND c", want: []string{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := getHostsGivenLimit(tc.limit, st, play)
			if err != nil {
				t.Fatalf("getHostsGivenLimit(%q): %v", tc.limit, err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("getHostsGivenLimit(%q) = %v, want %v", tc.limit, got, tc.want)
			}
			for _, name := range tc.want {
				if _, ok := got[name]; !ok {
					t.Errorf("getHostsGivenLimit(%q): missing host %q", tc.limit, name)
				}
			}
		})
	}
}

func TestLookupHostsGivenLimitUnknownNameIsError(t *testing.T) {
	inv, play := buildInventory()
	st := runState(t, inv)

	_, err := getHostsGivenLimit("nope", st, play)
	if err == nil {
		t.Fatal("expected an error for an unknown name")
	}
	var limitErr *LimitValidationError
	if !errors.As(err, &limitErr) {
		t.Fatalf("expected *LimitValidationError, got %T: %v", err, err)
	}
	var unknown *expression.UnknownNameError
	if !errors.As(limitErr.Err, &unknown) {
		t.Fatalf("expected *expression.UnknownNameError, got %T: %v", limitErr.Err, limitErr.Err)
	}
}
