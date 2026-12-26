package tasks

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/templatex"
)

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

	t.Run("aggregates carry check mode only for previews", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
		rs.ParsedFlags.CheckMode = true
		ts := mustDecodeTasks(t, `
- !shell {cmd: "true", with: {items: [1]}, save: loop}
- !shell {cmd: "true", with: {items: []}, save: empty}
- !echo {msg: hi, with: {items: [1]}, save: passive}
`)

		err := ts.Run(t.Context(), rs)

		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		for name, want := range map[string]any{"loop": true, "empty": true, "passive": nil} {
			result, ok := rs.Status.HostVariables["localhost"][name].(map[string]any)
			if !ok {
				t.Errorf("%s = %#v, want a saved map", name, rs.Status.HostVariables["localhost"][name])
				continue
			}
			if got := result["check_mode"]; got != want {
				t.Errorf("%s.check_mode = %v, want %v", name, got, want)
			}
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

	t.Run("each attempt starts from fresh nested data", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "solo")
		rs.Status.HostVariables["solo"]["config"] = map[string]any{"state": "original"}
		var seen []any
		module := barrierModule{query: func(_ context.Context, vars map[string]any) error {
			config := vars["config"].(map[string]any)
			seen = append(seen, config["state"])
			config["state"] = "changed by " + vars["item"].(string)
			return nil
		}}
		task := &Task{
			Module: module,
			With:   &modules.With{Items: &modules.ItemsSpec{Literal: []any{"a", "b"}}},
			And:    &modules.And{Retry: 1, Errors: modules.ErrorsIgnore},
			Report: &Report{Failed: mustCondition(t, "true")},
		}

		err := task.Run(t.Context(), rs)

		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if want := []any{"original", "original", "original", "original"}; !slices.Equal(seen, want) {
			t.Errorf("state seen by each attempt = %v, want %v", seen, want)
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
