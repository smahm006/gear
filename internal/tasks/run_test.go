package tasks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/events/render"
	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/templatex"
)

func TestTaskEvents(t *testing.T) {
	t.Run("literal banner", func(t *testing.T) {
		sink := &eventSinkSpy{}
		rs := newTestRunState(t, sink, "localhost")

		task := &Task{Name: "deploy {{ .version }}", Module: matchedModuleStub{}}

		err := task.Run(t.Context(), rs)
		rs.Stop() // drain the bus before reading the sink back

		if err != nil {
			t.Fatalf("Task.Run: %v", err)
		}
		var banners []string
		for _, e := range sink.events() {
			if b, ok := e.(events.TaskBanner); ok {
				banners = append(banners, b.Task)
			}
		}
		if len(banners) != 1 || banners[0] != "deploy {{ .version }}" {
			t.Fatalf("banners = %v, want exactly one unrendered %q", banners, "deploy {{ .version }}")
		}
	})

	t.Run("wrapped connection failure", func(t *testing.T) {
		sink := &eventSinkSpy{}
		bus := events.New()
		bus.Subscribe(sink)
		cause := errors.New("dial")
		var failure error = &connectError{cause}

		publishOutcome(bus, engine.TaskOutcome{Err: fmt.Errorf("prepare: %w", failure)})
		bus.Close()
		bus.Run()

		got := sink.events()
		if len(got) != 1 || got[0] != (events.HostConnectFailed{Err: cause}) {
			t.Errorf("events = %#v, want one HostConnectFailed with dial error", got)
		}
	})
}

func TestTaskRun(t *testing.T) {
	t.Run("no live hosts", func(t *testing.T) {
		sink := &eventSinkSpy{}
		rs := newTestRunState(t, sink, "localhost")
		rs.Status.FailedHosts["localhost"] = rs.Status.Hosts["localhost"]

		task := &Task{Name: "unreachable", Module: matchedModuleStub{}}

		err := task.Run(t.Context(), rs)

		if err == nil {
			t.Fatal("expected an error: every host in the play has already failed")
		}
		var noHosts *NoLiveHostsError
		if !errors.As(err, &noHosts) {
			t.Fatalf("got %T: %v, want *NoLiveHostsError", err, err)
		}
	})

	t.Run("false condition", func(t *testing.T) {
		sink := &eventSinkSpy{}
		rs := newTestRunState(t, sink, "localhost")

		condition, err := templatex.ParseCondition("false")
		if err != nil {
			t.Fatalf("ParseCondition: %v", err)
		}
		recorder := &recordingModuleSpy{}
		task := &Task{Name: "never runs", Module: recorder, condition: condition}

		err = task.Run(t.Context(), rs)
		rs.Stop()

		if err != nil {
			t.Fatalf("Task.Run: %v", err)
		}
		if len(recorder.queried) != 0 {
			t.Fatalf("module queried %d times, want 0 - condition was false", len(recorder.queried))
		}
		skipped := 0
		for _, e := range sink.events() {
			if ts, ok := e.(events.TaskStatus); ok && ts.Verdict == events.VerdictSkipped {
				skipped++
			}
		}
		if skipped != 1 {
			t.Fatalf("got %d skipped TaskStatus events, want 1", skipped)
		}
	})

	t.Run("scope defaults", func(t *testing.T) {
		sink := &eventSinkSpy{}
		rs := newTestRunState(t, sink, "only")
		rs.Status.HostVariables["only"]["server"] = map[string]any{"host": "host-value", "port": 22}
		rs.Status.HostVariables["only"]["untouched"] = "from-host"

		var captured map[string]any
		module := barrierModule{query: func(ctx context.Context, vars map[string]any) error {
			captured = vars
			return nil
		}}
		defaults := map[string]any{"server": map[string]any{"port": 2222, "note": "from-role"}}
		list := Tasks{{Name: "check", Module: module}}.Scoped("db", defaults, nil, nil, nil)

		err := list.Run(t.Context(), rs)
		rs.Stop()

		if err != nil {
			t.Fatal(err)
		}
		server, ok := captured["server"].(map[string]any)
		if !ok {
			t.Fatalf("vars[server] = %#v, want a map", captured["server"])
		}
		if server["host"] != "host-value" {
			t.Errorf("server[host] = %v, want host vars to win over absent role key", server["host"])
		}
		if server["port"] != 22 {
			t.Errorf("server[port] = %v, want host vars (22) to beat role defaults (2222)", server["port"])
		}
		if server["note"] != "from-role" {
			t.Errorf("server[note] = %v, want the role-only sibling key preserved", server["note"])
		}
		if captured["untouched"] != "from-host" {
			t.Errorf("vars[untouched] = %v, want the host-only top-level key preserved", captured["untouched"])
		}
		if defaults["server"].(map[string]any)["port"] != 2222 {
			t.Fatal("merging into vars mutated the scope's own defaults map")
		}
	})
}

func TestPlayScheduling(t *testing.T) {
	t.Run("host order crosses a role boundary", func(t *testing.T) {
		sink := &eventSinkSpy{}
		rs := newTestRunState(t, sink, "slow", "fast")
		rs.Status.PlayExecutionOrder = engine.HostOrder
		rs.Status.HostVariables["slow"]["slow"] = true
		advanced := make(chan struct{})
		first := barrierModule{query: func(ctx context.Context, vars map[string]any) error {
			if vars["section"] != "play" {
				t.Errorf("first section = %v", vars["section"])
			}
			if vars["slow"] == true {
				select {
				case <-advanced:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			return nil
		}}
		second := barrierModule{query: func(ctx context.Context, vars map[string]any) error {
			if vars["section"] != "role" {
				t.Errorf("second section = %v", vars["section"])
			}
			if vars["slow"] != true {
				close(advanced)
			}
			return nil
		}}
		list := Tasks{{Name: "first", Module: first}}.Scoped("", map[string]any{"section": "play"}, nil, nil, nil)
		list = append(list, Tasks{{Name: "second", Module: second}}.Scoped("db", map[string]any{"section": "role"}, nil, nil, nil)...)
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()

		err := list.Run(ctx, rs)

		if err != nil {
			t.Fatal(err)
		}
		if len(rs.Status.FailedHosts) != 0 {
			t.Errorf("failed hosts = %v", rs.Status.FailedHosts)
		}
		rs.Stop()
		var banners int
		for _, e := range sink.events() {
			if _, ok := e.(events.TaskBanner); ok {
				banners++
			}
		}
		if banners != 2 {
			t.Errorf("banners = %d, want 2", banners)
		}
	})

	t.Run("one fork is deterministic", func(t *testing.T) {
		var first string
		for i := 0; i < 100; i++ {
			var buf bytes.Buffer
			plain := render.NewPlain(&buf, &buf, 0)
			rs := newTestRunState(t, plain, "127.0.0.2", "localhost")
			rs.ParsedFlags.Forks = 1
			rs.Status.PlayExecutionOrder = engine.TaskOrder

			task := &Task{Name: "deploy", Module: matchedModuleStub{}}
			if err := task.Run(t.Context(), rs); err != nil {
				t.Fatalf("run %d: Task.Run: %v", i, err)
			}
			rs.Stop()

			got := buf.String()
			if i == 0 {
				first = got
				a, b := strings.Index(got, "127.0.0.2"), strings.Index(got, "localhost")
				if a < 0 || b <= a {
					t.Fatalf("expected both hosts in lexical order, got %q", got)
				}
				continue
			}
			if got != first {
				t.Fatalf("run %d: transcript =\n%s\nwant (same as run 0):\n%s", i, got, first)
			}
		}
	})
}

func TestRunTaskSudoResolvesIntoVars(t *testing.T) {
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "localhost")
	rs.ParsedFlags.Sudo = "alice"
	rs.Status.PlaySudo = modules.SudoUser("bob")

	recorder := &recordingModuleSpy{}
	task := &Task{Name: "whoami", Module: recorder, With: &modules.With{Sudo: modules.SudoUser("carol")}}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}

	if len(recorder.queried) != 1 {
		t.Fatalf("module queried %d times, want 1", len(recorder.queried))
	}
	if got := recorder.queried[0]["gear_sudo"]; got != "carol" {
		t.Fatalf("gear_sudo = %v, want task-level %q to win", got, "carol")
	}
}
