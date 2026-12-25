package tasks

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/templatex"
)

func TestResolveItems(t *testing.T) {
	web01 := map[string]any{"name": "web01", "port": 80}
	web02 := map[string]any{"name": "web02", "port": 81}
	for _, tt := range []struct {
		name      string
		spec      modules.ItemsSpec
		key       string
		want      []engine.LoopItem
		wantKeyed bool
	}{
		{
			name: "ordered duplicates",
			spec: modules.ItemsSpec{Literal: []any{"nginx", "redis", "nginx"}},
			want: []engine.LoopItem{{Value: "nginx"}, {Value: "redis"}, {Value: "nginx"}},
		},
		{
			name:      "keyed by field",
			spec:      modules.ItemsSpec{Literal: []any{web01, web02}},
			key:       "name",
			want:      []engine.LoopItem{{Key: "web01", Value: web01}, {Key: "web02", Value: web02}},
			wantKeyed: true,
		},
		{
			name: "sorted dictionary",
			spec: modules.ItemsSpec{LiteralMap: map[string]any{"b": 2, "a": 1, "c": 3}},
			want: []engine.LoopItem{
				{Key: "a", Value: map[string]any{"key": "a", "value": 1}},
				{Key: "b", Value: map[string]any{"key": "b", "value": 2}},
				{Key: "c", Value: map[string]any{"key": "c", "value": 3}},
			},
			wantKeyed: true,
		},
		{
			name:      "empty dictionary",
			spec:      modules.ItemsSpec{LiteralMap: map[string]any{}},
			want:      []engine.LoopItem{},
			wantKeyed: true,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, keyed, err := resolveItems(&tt.spec, tt.key, nil)

			if err != nil {
				t.Fatalf("resolveItems: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) || keyed != tt.wantKeyed {
				t.Errorf("resolveItems = %+v, keyed %t, want %+v, keyed %t", got, keyed, tt.want, tt.wantKeyed)
			}
		})
	}
}

func TestResolveItemsRejectsInvalidInput(t *testing.T) {
	for _, tt := range []struct {
		name string
		spec modules.ItemsSpec
		key  string
		vars map[string]any
		want error
	}{
		{
			name: "redundant key",
			spec: modules.ItemsSpec{LiteralMap: map[string]any{"a": 1}},
			key:  "name",
			want: &RedundantKeySelectorError{},
		},
		{
			name: "missing field",
			spec: modules.ItemsSpec{Literal: []any{map[string]any{"other": "x"}}},
			key:  "name",
			want: &MissingKeyFieldError{Key: "name"},
		},
		{
			name: "null key",
			spec: modules.ItemsSpec{Literal: []any{map[string]any{"name": nil}}},
			key:  "name",
			want: &NullKeyError{Key: "name"},
		},
		{
			name: "composite key",
			spec: modules.ItemsSpec{Literal: []any{map[string]any{"name": []any{"x"}}}},
			key:  "name",
			want: &CompositeKeyError{Key: "name"},
		},
		{
			name: "scalar source",
			spec: modules.ItemsSpec{VarName: "scalar"},
			vars: map[string]any{"scalar": "just a string"},
			want: &InvalidItemsVariableError{Name: "scalar"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := resolveItems(&tt.spec, tt.key, tt.vars)

			if !reflect.DeepEqual(err, tt.want) {
				t.Errorf("resolveItems error = %#v, want %#v", err, tt.want)
			}
		})
	}
}

func TestValidateItemsLiteral(t *testing.T) {
	t.Run("duplicate key", func(t *testing.T) {
		web01 := map[string]any{"name": "web01"}

		err := validateItemsLiteral(&modules.ItemsSpec{Literal: []any{web01, web01}}, "name")

		var duplicate *DuplicateItemKeyError
		if !errors.As(err, &duplicate) || duplicate.Key != "web01" {
			t.Errorf("validateItemsLiteral = %v, want *DuplicateItemKeyError for web01", err)
		}
	})

	t.Run("variable source", func(t *testing.T) {
		// Each host resolves the variable at run time.
		err := validateItemsLiteral(&modules.ItemsSpec{VarName: "my_list"}, "")

		if err != nil {
			t.Errorf("validateItemsLiteral = %v, want nil", err)
		}
	})
}

func TestLoopResults(t *testing.T) {
	t.Run("keyed", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "solo")
		ts := mustDecodeTasks(t, `
- !shell {cmd: "echo {{ .item }}", with: {items: [nginx, redis, postgres], key: item}, save: services}
`)

		if err := ts.Run(t.Context(), rs); err != nil {
			t.Fatalf("Run: %v", err)
		}

		vars := rs.Status.HostVariables["solo"]
		for path, want := range map[string]string{
			"services.results.redis.out":  "redis\n",
			"services.results.redis.item": "redis",
		} {
			if got, err := templatex.Lookup(vars, path); err != nil || got != want {
				t.Errorf("%s = %v, %v, want %q", path, got, err, want)
			}
		}
	})

	t.Run("per host", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "short", "long")
		rs.Save("short", map[string]any{"my_list": []any{"a", "b"}})
		rs.Save("long", map[string]any{"my_list": []any{"w", "x", "y", "z"}})
		ts := mustDecodeTasks(t, `- !shell {cmd: "echo {{ .item }}", with: {items: my_list}, save: result}`)

		if err := ts.Run(t.Context(), rs); err != nil {
			t.Fatalf("Run: %v", err)
		}

		for host, want := range map[string][]string{
			"short": {"a\n", "b\n"},
			"long":  {"w\n", "x\n", "y\n", "z\n"},
		} {
			results := rs.Status.HostVariables[host]["result"].(map[string]any)["results"].([]any)
			var got []string
			for _, result := range results {
				got = append(got, result.(map[string]any)["out"].(string))
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s outputs = %q, want %q", host, got, want)
			}
		}
	})

	t.Run("empty without dialling", func(t *testing.T) {
		rs := unreachableRunState(t, &eventSinkSpy{})
		ts := mustDecodeTasks(t, `- !shell {cmd: "echo {{ .item }}", with: {items: []}, save: result}`)

		if err := ts.Run(t.Context(), rs); err != nil {
			t.Fatalf("Run = %v, want an empty loop to open no connection", err)
		}

		result, _ := rs.Status.HostVariables["unreachable"]["result"].(map[string]any)
		if result["skip_reason"] != "empty_items" {
			t.Errorf("skip_reason = %v, want empty_items", result["skip_reason"])
		}
		if list, ok := result["results"].([]any); !ok || len(list) != 0 {
			t.Errorf("results = %#v, want an empty list", result["results"])
		}
	})

	t.Run("skipped item", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "solo")
		ts := mustDecodeTasks(t, `
- !shell {cmd: "echo {{ .item }}", with: {items: [a, b, c], condition: 'ne .item "b"'}, save: result}
`)

		if err := ts.Run(t.Context(), rs); err != nil {
			t.Fatalf("Run: %v", err)
		}

		vars := rs.Status.HostVariables["solo"]
		if got, err := templatex.Resolve("{{ (index .result.results 1).skipped }}", vars); err != nil || got != true {
			t.Errorf("results[1].skipped = %v, %v, want true", got, err)
		}
		_, err := templatex.Resolve("{{ (index .result.results 1).rc }}", vars)
		var unavailable *templatex.UnavailableSkippedFieldError
		if !errors.As(err, &unavailable) {
			t.Errorf("results[1].rc error = %v, want *UnavailableSkippedFieldError", err)
		}
		if got, err := templatex.Resolve("{{ (index .result.results 2).out }}", vars); err != nil || got != "c\n" {
			t.Errorf("results[2].out = %q, %v, want c", got, err)
		}
	})

	t.Run("saved changes", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "solo")
		rs.ParsedFlags.CheckMode = true
		ts := Tasks{{Module: &previewModuleStub{verdict: exchange.NeedsModification}, Save: "made"}}
		ts = append(ts, mustDecodeTasks(t, `
- !echo {msg: "{{ .item }}", with: {items: made.changes, key: item}, save: said}
`)...)

		if err := ts.Run(t.Context(), rs); err != nil {
			t.Fatalf("Run: %v", err)
		}

		results := rs.Status.HostVariables["solo"]["said"].(map[string]any)["results"].(map[string]any)
		if _, ok := results["mode"]; !ok || len(results) != 1 {
			t.Errorf("results = %v, want only the changed field mode", results)
		}
	})
}

func TestLoopScope(t *testing.T) {
	t.Run("item does not leak", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "solo")
		ts := mustDecodeTasks(t, `
- !shell {name: loop, cmd: "echo {{ .item }}", with: {items: [a, b]}}
- !shell {name: after, cmd: "echo {{ .item }}"}
`)

		err := ts.Run(t.Context(), rs)

		if want := `task "after": no live hosts remain`; err == nil || err.Error() != want {
			t.Errorf("Run = %v, want %q from the undefined item", err, want)
		}
	})

	t.Run("missing source is reported", func(t *testing.T) {
		sink := &eventSinkSpy{}
		rs := newTestRunState(t, sink, "solo")
		ts := mustDecodeTasks(t, `- !echo {msg: ok, with: {items: missing}}`)

		err := ts.Run(t.Context(), rs)
		rs.Stop()

		var no_hosts *NoLiveHostsError
		if !errors.As(err, &no_hosts) {
			t.Errorf("Run = %v, want *NoLiveHostsError", err)
		}
		want := `items: variable "missing" is not defined`
		if failed := taskFailedEventsFor(sink, "solo"); len(failed) != 1 || failed[0].Message != want {
			t.Errorf("failures = %+v, want one with message %q", failed, want)
		}
	})
}

func TestValidateItemsLiteralNilSpecIsNoOp(t *testing.T) {
	if err := validateItemsLiteral(nil, ""); err != nil {
		t.Fatalf("validateItemsLiteral(nil): %v", err)
	}
}
