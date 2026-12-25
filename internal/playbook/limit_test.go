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

func TestResolveLimit(t *testing.T) {
	flat, flatPlay := buildInventory()
	content := `
production:
  frontend:
    hosts: [web1, web2]
  backend:
    hosts: [db1]
canary:
  hosts: [web1, lab1]
staging:
  hosts: [stage1]
spare:
  hosts: []
`
	nested := inventory.NewInventory()
	if err := nested.Load(writePlaybookFile(t, t.TempDir(), "inventory.yml", content)); err != nil {
		t.Fatal(err)
	}
	production := &Play{Name: "test", Groups: []string{"production"}}
	frontend := &Play{Name: "test", Groups: []string{"frontend"}}

	for _, tc := range []struct {
		name  string
		inv   *inventory.Inventory
		play  *Play
		limit string
		want  []string
	}{
		{name: "or union", inv: flat, play: flatPlay, limit: "a OR b", want: []string{"a", "b"}},
		{name: "bare negation stays in play", inv: flat, play: flatPlay, limit: "NOT a", want: []string{"b"}},
		{name: "host outside play is empty not error", inv: flat, play: flatPlay, limit: "c", want: []string{}},
		{name: "subgroup of a listed group", inv: nested, play: production, limit: "frontend", want: []string{"web1", "web2"}},
		{name: "parent of a listed group", inv: nested, play: frontend, limit: "production", want: []string{"web1", "web2"}},
		{name: "group sharing some hosts", inv: nested, play: production, limit: "canary", want: []string{"web1"}},
		{name: "group sharing no hosts", inv: nested, play: production, limit: "staging", want: []string{}},
		{name: "not a group with no hosts", inv: nested, play: frontend, limit: "NOT spare", want: []string{"web1", "web2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveLimit(tc.limit, tc.inv, tc.play)

			if err != nil {
				t.Fatalf("resolveLimit(%q): %v", tc.limit, err)
			}
			if hosts := slices.Sorted(maps.Keys(got)); !slices.Equal(hosts, tc.want) {
				t.Errorf("resolveLimit(%q) = %v, want %v", tc.limit, hosts, tc.want)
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

func TestLimitSelection(t *testing.T) {
	for _, tc := range []struct {
		name  string
		limit string
		want  string
	}{
		{name: "selected", limit: "ga AND NOT b", want: "a"},
		{name: "empty", limit: "gc"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writePlaybookFile(t, t.TempDir(), "site.yml", "- groups: [ga, gb]\n")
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
