// handlers_run_test.go exercises immediate handler delivery (D3, D7)
// end to end through Tasks.Run - the runtime half of handlers.go, wired
// through engine.Task.Handlers and Task.deliver. Load-time validation of
// subscribe and notify lives in validate_test.go.

package tasks

import (
	"errors"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/tasks/modules"
)

// echoMessages returns every TaskEcho message published for a task named
// name, in publish order.
func echoMessages(evs []events.Event, name string) []string {
	var out []string
	for _, e := range evs {
		if echo, ok := e.(events.TaskEcho); ok && echo.Task == name {
			out = append(out, echo.Message)
		}
	}
	return out
}

func echoTask(name, subscribe string) *Task {
	return &Task{Name: name, Module: &modules.Echo{Msg: name + " ran"}, With: &modules.With{Subscribe: subscribe}}
}

func TestNotifyDispatchesMatchingSubscriberAfterChange(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "solo")

	handlers := Tasks{echoTask("restart nginx", "web changed")}.Scoped("", nil, nil, nil, nil)
	trigger := Tasks{{Name: "configure", Module: shellModule(t, "true"), And: &modules.And{Notify: "web changed"}}}.
		Scoped("", nil, nil, nil, handlers)

	if err := trigger.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rs.Stop()
	if got := echoMessages(sink.events(), "restart nginx"); len(got) != 1 {
		t.Fatalf("handler ran %d times, want exactly once: %v", len(got), got)
	}
}

func TestNotifySkipsOnUnchangedResult(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "solo")

	handlers := Tasks{echoTask("restart nginx", "web changed")}.Scoped("", nil, nil, nil, nil)
	trigger := Tasks{{Name: "configure", Module: matchedModule{}, And: &modules.And{Notify: "web changed"}}}.
		Scoped("", nil, nil, nil, handlers)

	if err := trigger.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rs.Stop()
	if got := echoMessages(sink.events(), "restart nginx"); len(got) != 0 {
		t.Fatalf("an unchanged trigger must never notify, got %v", got)
	}
}

func TestNotifySkipsOnIgnoredFailure(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "solo")

	handlers := Tasks{echoTask("restart nginx", "web changed")}.Scoped("", nil, nil, nil, nil)
	trigger := Tasks{{
		Name:   "configure",
		Module: shellModule(t, "exit 1"),
		Report: &Report{Changed: mustCondition(t, "true")},
		And:    &modules.And{Notify: "web changed", Errors: modules.ErrorsIgnore},
	}}.Scoped("", nil, nil, nil, handlers)

	if err := trigger.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rs.Stop()
	if got := echoMessages(sink.events(), "restart nginx"); len(got) != 0 {
		t.Fatalf("an ignored failure must never notify, even when report.changed overrides it, got %v", got)
	}
}

func TestNotifyFiresOnceAfterEventualRetrySuccess(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "solo")

	handlers := Tasks{echoTask("restart nginx", "web changed")}.Scoped("", nil, nil, nil, nil)
	trigger := Tasks{{
		Name:   "configure",
		Module: &eventuallySucceedsModule{fails: 2},
		And:    &modules.And{Retry: 5, Notify: "web changed"},
	}}.Scoped("", nil, nil, nil, handlers)

	if err := trigger.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rs.Stop()
	if got := echoMessages(sink.events(), "restart nginx"); len(got) != 1 {
		t.Fatalf("handler ran %d times across retried attempts, want exactly once: %v", len(got), got)
	}
}

func TestNotifyFiresIndependentlyForEachRepeatedTrigger(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "solo")

	handlers := Tasks{echoTask("restart nginx", "web changed")}.Scoped("", nil, nil, nil, nil)
	trigger := Tasks{
		{Name: "first", Module: shellModule(t, "true"), And: &modules.And{Notify: "web changed"}},
		{Name: "second", Module: shellModule(t, "true"), And: &modules.And{Notify: "web changed"}},
	}.Scoped("", nil, nil, nil, handlers)

	if err := trigger.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rs.Stop()
	if got := echoMessages(sink.events(), "restart nginx"); len(got) != 2 {
		t.Fatalf("handler ran %d times for two independent triggers, want 2: %v", len(got), got)
	}
}

// TestNotifyDeliversRoleThenPlaySubscribersInOrder proves the
// implementation default: a role's own private handlers run before the
// play's own, each in declaration order.
func TestNotifyDeliversRoleThenPlaySubscribersInOrder(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "solo")

	roleHandlers := Tasks{echoTask("role handler", "web changed")}.Scoped("web", nil, nil, nil, nil)
	playHandlers := Tasks{echoTask("play handler", "web changed")}.Scoped("", nil, nil, nil, nil)
	trigger := Tasks{{Name: "configure", Module: shellModule(t, "true"), And: &modules.And{Notify: "web changed"}}}.
		Scoped("web", nil, nil, roleHandlers, playHandlers)

	if err := trigger.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rs.Stop()
	var order []string
	for _, e := range sink.events() {
		if echo, ok := e.(events.TaskEcho); ok {
			order = append(order, echo.Task)
		}
	}
	want := []string{"role handler", "play handler"}
	if len(order) != 2 || order[0] != want[0] || order[1] != want[1] {
		t.Fatalf("delivery order = %v, want %v (role before play)", order, want)
	}
}

// TestNotifyBlockAggregateFiresExactlyOnce proves D8: a block's own
// and.notify triggers once from its aggregate result, never once per
// child, even though two children in it each change.
func TestNotifyBlockAggregateFiresExactlyOnce(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "solo")

	handlers := Tasks{echoTask("restart nginx", "configuration changed")}.Scoped("", nil, nil, nil, nil)
	block := &Task{
		Name: "configure",
		Block: &Block{Tasks: Tasks{
			{Name: "a", Module: shellModule(t, "true")},
			{Name: "b", Module: shellModule(t, "true")},
		}},
		And: &modules.And{Notify: "configuration changed"},
	}
	trigger := Tasks{block}.Scoped("", nil, nil, nil, handlers)

	if err := trigger.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rs.Stop()
	if got := echoMessages(sink.events(), "restart nginx"); len(got) != 1 {
		t.Fatalf("block aggregate notify fired %d times, want exactly once: %v", len(got), got)
	}
}

// TestNotifyLoopAggregateFiresExactlyOnce proves D15: a looping task's
// own and.notify triggers once from the loop's aggregate, never once per
// item.
func TestNotifyLoopAggregateFiresExactlyOnce(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "solo")

	handlers := Tasks{echoTask("restart nginx", "services changed")}.Scoped("", nil, nil, nil, nil)
	loop := &Task{
		Name:   "restart services",
		Module: shellModule(t, "true"),
		With:   &modules.With{Items: &modules.ItemsSpec{Literal: []interface{}{"a", "b", "c"}}},
		And:    &modules.And{Notify: "services changed"},
	}
	trigger := Tasks{loop}.Scoped("", nil, nil, nil, handlers)

	if err := trigger.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rs.Stop()
	if got := echoMessages(sink.events(), "restart nginx"); len(got) != 1 {
		t.Fatalf("loop aggregate notify fired %d times, want exactly once: %v", len(got), got)
	}
}

// TestNotifyChildInsideBlockDeliversImmediatelyOnItsOwn proves D8's
// "child notifications still run immediately": a child's own and.notify
// fires independently of whatever the enclosing block itself declares.
func TestNotifyChildInsideBlockDeliversImmediatelyOnItsOwn(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "solo")

	handlers := Tasks{echoTask("child handler", "child changed")}.Scoped("", nil, nil, nil, nil)
	block := &Task{
		Name: "configure",
		Block: &Block{Tasks: Tasks{
			{Name: "a", Module: shellModule(t, "true"), And: &modules.And{Notify: "child changed"}},
		}},
	}
	trigger := Tasks{block}.Scoped("", nil, nil, nil, handlers)

	if err := trigger.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rs.Stop()
	if got := echoMessages(sink.events(), "child handler"); len(got) != 1 {
		t.Fatalf("child's own notify ran %d times, want exactly once: %v", len(got), got)
	}
}

// TestNotifyDynamicNameResolvesPerHost proves D5: a templated and.notify
// renders against the host's own variables and matches by rendered name.
func TestNotifyDynamicNameResolvesPerHost(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "solo")
	rs.Save("solo", map[string]interface{}{"signal": "web changed"})

	handlers := Tasks{echoTask("restart nginx", "web changed")}.Scoped("", nil, nil, nil, nil)
	trigger := Tasks{{Name: "configure", Module: shellModule(t, "true"), And: &modules.And{Notify: "{{ .signal }}"}}}.
		Scoped("", nil, nil, nil, handlers)

	if err := trigger.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rs.Stop()
	if got := echoMessages(sink.events(), "restart nginx"); len(got) != 1 {
		t.Fatalf("templated notify ran %d times, want exactly once: %v", len(got), got)
	}
}

// TestNotifyDynamicNameFailsThatHostOnMiss proves D5: a templated
// and.notify resolving to a name with no visible subscriber is a hard
// error for that host, not a silent no-op.
func TestNotifyDynamicNameFailsThatHostOnMiss(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "solo")
	rs.Save("solo", map[string]interface{}{"signal": "no such handler"})

	handlers := Tasks{echoTask("restart nginx", "web changed")}.Scoped("", nil, nil, nil, nil)
	trigger := Tasks{{Name: "configure", Module: shellModule(t, "true"), And: &modules.And{Notify: "{{ .signal }}"}}}.
		Scoped("", nil, nil, nil, handlers)

	err := trigger.Run(t.Context(), rs)
	rs.Stop()
	var noHosts *NoLiveHostsError
	if !errors.As(err, &noHosts) {
		t.Fatalf("Run error = %v, want *NoLiveHostsError - the only host must drop on an unmatched dynamic notify", err)
	}
	if noHosts.Task != "configure" {
		t.Errorf("failed task = %q, want configure", noHosts.Task)
	}
	var failed events.TaskFailed
	var found bool
	for _, e := range sink.events() {
		if tf, ok := e.(events.TaskFailed); ok {
			failed, found = tf, true
		}
	}
	if !found || !strings.Contains(failed.Message, "no such handler") {
		t.Fatalf("TaskFailed message = %q, want it to name the unmatched rendered notify", failed.Message)
	}
}

// TestNotifyHandlerFailureStopsSubsequentWork proves D7: an unhandled
// handler failure uses the normal failure policy and drops the host, so
// no later task in the play runs for it.
func TestNotifyHandlerFailureStopsSubsequentWork(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "solo")

	failingHandler := &Task{Name: "broken handler", Module: &modules.Fail{}, With: &modules.With{Subscribe: "web changed"}}
	handlers := Tasks{failingHandler}.Scoped("", nil, nil, nil, nil)
	after := &recordingModule{}
	trigger := Tasks{
		{Name: "configure", Module: shellModule(t, "true"), And: &modules.And{Notify: "web changed"}},
		{Name: "after", Module: after},
	}.Scoped("", nil, nil, nil, handlers)

	err := trigger.Run(t.Context(), rs)
	if err == nil {
		t.Fatal("expected an unhandled handler failure to stop the host")
	}
	if len(after.queried) != 0 {
		t.Error("a task after a handler failure must never run on the dropped host")
	}
}

func TestRoleIsAnnouncedOnceAcrossBlocksAndHandlers(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "a", "b")
	handlers := Tasks{echoTask("restart", "changed")}.Scoped("web", nil, nil, nil, nil)
	ts := mustDecodeTasks(t, `
- !echo {name: none, msg: hi, with: {items: []}}
- !block
  tasks:
    - !shell {cmd: "true", and: {notify: changed}}
`).Scoped("web", nil, nil, handlers, nil)
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rs.Stop()

	var roles, empty_banners int
	for _, ev := range sink.events() {
		switch e := ev.(type) {
		case events.RoleStart:
			roles++
		case events.TaskBanner:
			if e.Task == "none" {
				empty_banners++
			}
		}
	}
	if roles != 1 {
		t.Errorf("RoleStart published %d times, want 1", roles)
	}
	if empty_banners != 1 {
		t.Errorf("empty loop banner published %d times, want 1", empty_banners)
	}
}

func TestNotifyTemplateCanReadCheckMode(t *testing.T) {
	for _, check := range []bool{false, true} {
		sink := &collectSink{}
		rs := newTestRunState(t, sink, "solo")
		rs.ParsedFlags.CheckMode = check
		handlers := Tasks{echoTask("restart", "check-true"), echoTask("restart", "check-false")}.Scoped("", nil, nil, nil, nil)
		ts := Tasks{{
			Name:   "t",
			Module: shellModule(t, "true"),
			And:    &modules.And{Notify: "check-{{ .gear_check_mode }}"},
		}}.Scoped("", nil, nil, nil, handlers)
		if err := ts.Run(t.Context(), rs); err != nil {
			t.Errorf("check %v: Run: %v", check, err)
		}
		rs.Stop()
		if got := echoMessages(sink.events(), "restart"); len(got) != 1 {
			t.Errorf("check %v: handler ran %d times, want 1", check, len(got))
		}
	}
}
