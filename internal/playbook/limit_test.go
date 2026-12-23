package playbook

import (
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/expression"
	"github.com/smahm006/gear/internal/inventory"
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

func TestResolveLimit(t *testing.T) {
	inv, play := buildInventory()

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
			got, err := resolveLimit(tc.limit, inv, play)
			if err != nil {
				t.Fatalf("resolveLimit(%q): %v", tc.limit, err)
			}
			if !slices.Equal(slices.Sorted(maps.Keys(got)), tc.want) {
				t.Fatalf("resolveLimit(%q) = %v, want %v", tc.limit, got, tc.want)
			}
		})
	}
}

func TestResolveLimitUnknownNameIsError(t *testing.T) {
	inv, play := buildInventory()

	_, err := resolveLimit("nope", inv, play)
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

func TestPlaybookLimitSelection(t *testing.T) {
	for _, tc := range []struct {
		limit string
		want  string
	}{
		{limit: "ga AND NOT b", want: "a"},
		{limit: "gc"},
	} {
		t.Run(tc.limit, func(t *testing.T) {
			path := writeSite(t, t.TempDir(), "- groups: [ga, gb]\n")
			rs := buildThreeHostRunState(t, path, nil)
			rs.ParsedFlags.Limit = tc.limit
			book := NewPlaybook()
			if err := book.Load(rs.ParsedFlags, &cli.Config{}, rs.Inventory); err != nil {
				t.Fatal(err)
			}
			err := book.Run(t.Context(), rs)
			if tc.want == "" {
				var invalid *PlayValidationError
				if !errors.As(err, &invalid) {
					t.Errorf("Run() = %v, want empty selection error", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if hosts := rs.Status.Hosts; len(hosts) != 1 || hosts[tc.want] == nil {
				t.Errorf("selected hosts = %v, want only %q", hosts, tc.want)
			}
		})
	}
}
