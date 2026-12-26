package tasks

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/tasks/modules"
)

func TestHandlerPreview(t *testing.T) {
	for _, tt := range []struct {
		name  string
		tasks Tasks
		// wantPotential holds the uncertainty of each expected notification.
		wantPotential []bool
		// wantLeaves counts potential changes in the summary, without aggregates.
		wantLeaves int
	}{
		{
			name: "predicted change",
			tasks: Tasks{{
				Module: &previewModuleStub{verdict: exchange.NeedsModification},
				And:    &modules.And{Notify: "update"},
			}},
			wantPotential: []bool{false},
		},
		{
			name: "false condition",
			tasks: mustDecodeTasks(t, `
- !shell {cmd: echo hi, with: {condition: "false"}, and: {notify: update}}
`),
		},
		{
			name: "block aggregate",
			tasks: mustDecodeTasks(t, `
- !block
  and: {notify: update}
  tasks:
    - !shell {cmd: echo hi}
`),
			wantPotential: []bool{true},
			wantLeaves:    1,
		},
		{
			// The host's own rc must not stand in for the missing one.
			name: "unavailable output",
			tasks: mustDecodeTasks(t, `
- !shell {cmd: echo hi, report: {changed: eq .rc 0}, and: {notify: update}}
`),
			wantPotential: []bool{true},
			wantLeaves:    1,
		},
		{
			// The report silences the block, not the uncertainty of its child.
			name: "explicitly unchanged",
			tasks: mustDecodeTasks(t, `
- !block
  report: {changed: false}
  and: {notify: update}
  tasks:
    - !shell {cmd: echo hi}
`),
			wantLeaves: 1,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sink := &eventSinkSpy{}
			rs := newTestRunState(t, sink, "solo")
			rs.ParsedFlags.CheckMode = true
			rs.Save("solo", map[string]any{"rc": 1})
			handlers := Tasks{echoTask("handler", "update")}.Scoped("", nil, nil, nil, nil)
			ts := tt.tasks.Scoped("", nil, nil, nil, handlers)

			err := ts.Run(t.Context(), rs)
			rs.Stop()

			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			var potential []bool
			var leaves int
			for _, event := range sink.events() {
				switch e := event.(type) {
				case events.NotificationPreview:
					potential = append(potential, e.Potential)
				case events.Summary:
					leaves = e.Counts["solo"].Potential
				}
			}
			if !slices.Equal(potential, tt.wantPotential) {
				t.Errorf("notifications by potential = %v, want %v", potential, tt.wantPotential)
			}
			if leaves != tt.wantLeaves {
				t.Errorf("potential changes in the summary = %d, want %d", leaves, tt.wantLeaves)
			}
			if got := echoedTasks(sink); len(got) != len(tt.wantPotential) {
				t.Errorf("handler runs = %d, want %d", len(got), len(tt.wantPotential))
			}
		})
	}

	t.Run("nested handler", func(t *testing.T) {
		sink := &eventSinkSpy{}
		rs := newTestRunState(t, sink, "solo")
		rs.ParsedFlags.CheckMode = true
		path := filepath.Join(t.TempDir(), "marker")
		if err := os.WriteFile(path, []byte("original"), 0o600); err != nil {
			t.Fatal(err)
		}
		rs.Save("solo", map[string]any{"marker": path})
		handlers := mustDecodeTasks(t, `
- !block
  with: {subscribe: update, items: [one, two]}
  tasks:
    - !shell {cmd: "printf changed > '{{ .marker }}'"}
`).Scoped("", nil, nil, nil, nil)
		ts := mustDecodeTasks(t, `
- !shell
  cmd: "printf changed > '{{ .marker }}'"
  with: {items: [a, b]}
  and: {notify: update}
`).Scoped("", nil, nil, nil, handlers)

		err := ts.Run(t.Context(), rs)
		rs.Stop()

		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		data, err := os.ReadFile(path)
		if err != nil || string(data) != "original" {
			t.Errorf("marker = %q, %v, want original", data, err)
		}
		var previews []events.NotificationPreview
		var counts events.HostCounts
		for _, event := range sink.events() {
			switch e := event.(type) {
			case events.NotificationPreview:
				previews = append(previews, e)
			case events.Summary:
				counts = e.Counts["solo"]
			}
		}
		if len(previews) != 1 || previews[0].Host != "solo" || previews[0].Name != "update" || !previews[0].Potential {
			t.Errorf("notifications = %+v, want one potential update on solo", previews)
		}
		if want := (events.HostCounts{Potential: 2, Skipped: 2}); counts != want {
			t.Errorf("counts = %+v, want %+v", counts, want)
		}
	})
}

func TestHandlerDelivery(t *testing.T) {
	for _, tt := range []struct {
		name         string
		tasks        Tasks
		roleHandlers Tasks
		playHandlers Tasks
		checkMode    bool
		want         []string
	}{
		{
			name:         "unchanged",
			tasks:        Tasks{{Module: matchedModuleStub{}, And: &modules.And{Notify: "update"}}},
			playHandlers: Tasks{echoTask("handler", "update")},
		},
		{
			// The report claims a change, yet a failure never notifies.
			name: "ignored failure",
			tasks: mustDecodeTasks(t, `
- !shell {cmd: exit 1, report: {changed: true}, and: {notify: update, errors: ignore}}
`),
			playHandlers: Tasks{echoTask("handler", "update")},
		},
		{
			name: "each trigger",
			tasks: mustDecodeTasks(t, `
- !shell {cmd: "true", and: {notify: update}}
- !shell {cmd: "true", and: {notify: update}}
`),
			playHandlers: Tasks{echoTask("handler", "update")},
			want:         []string{"handler", "handler"},
		},
		{
			name: "role before play",
			tasks: mustDecodeTasks(t, `
- !shell {cmd: "true", and: {notify: update}}
`),
			roleHandlers: Tasks{echoTask("role handler", "update")},
			playHandlers: Tasks{echoTask("play handler", "update")},
			want:         []string{"role handler", "play handler"},
		},
		{
			name: "loop once",
			tasks: mustDecodeTasks(t, `
- !shell {cmd: "true", with: {items: [a, b, c]}, and: {notify: update}}
`),
			playHandlers: Tasks{echoTask("handler", "update")},
			want:         []string{"handler"},
		},
		{
			name: "block and child",
			tasks: mustDecodeTasks(t, `
- !block
  and: {notify: block update}
  tasks:
    - !shell {cmd: "true", and: {notify: child update}}
    - !shell {cmd: "true"}
`),
			playHandlers: Tasks{echoTask("block handler", "block update"), echoTask("child handler", "child update")},
			want:         []string{"child handler", "block handler"},
		},
		{
			name: "check mode name",
			tasks: mustDecodeTasks(t, `
- !shell {cmd: "true", and: {notify: "check-{{ .gear_check_mode }}"}}
`),
			playHandlers: Tasks{echoTask("handler", "check-true")},
			checkMode:    true,
			want:         []string{"handler"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sink := &eventSinkSpy{}
			rs := newTestRunState(t, sink, "solo")
			rs.ParsedFlags.CheckMode = tt.checkMode
			roleHandlers := tt.roleHandlers.Scoped("web", nil, nil, nil, nil)
			playHandlers := tt.playHandlers.Scoped("", nil, nil, nil, nil)
			ts := tt.tasks.Scoped("web", nil, nil, roleHandlers, playHandlers)

			err := ts.Run(t.Context(), rs)
			rs.Stop()

			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if got := echoedTasks(sink); !slices.Equal(got, tt.want) {
				t.Errorf("handler runs = %v, want %v", got, tt.want)
			}
		})
	}

	t.Run("after retry", func(t *testing.T) {
		// Virtual time skips the retry delays.
		synctest.Test(t, func(t *testing.T) {
			sink := &eventSinkSpy{}
			rs := newTestRunState(t, sink, "solo")
			handlers := Tasks{echoTask("handler", "update")}.Scoped("", nil, nil, nil, nil)
			ts := Tasks{{
				Module: &flakyModuleStub{fails: 2},
				And:    &modules.And{Retry: 5, Notify: "update"},
			}}.Scoped("", nil, nil, nil, handlers)

			err := ts.Run(t.Context(), rs)
			rs.Stop()

			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if got := echoedTasks(sink); len(got) != 1 {
				t.Errorf("handler runs = %d, want 1", len(got))
			}
		})
	})

	t.Run("name per host", func(t *testing.T) {
		sink := &eventSinkSpy{}
		rs := newTestRunState(t, sink, "alpha", "beta")
		rs.Save("alpha", map[string]any{"signal": "alpha update"})
		rs.Save("beta", map[string]any{"signal": "beta update"})
		handlers := Tasks{echoTask("alpha handler", "alpha update"), echoTask("beta handler", "beta update")}.Scoped("", nil, nil, nil, nil)
		ts := mustDecodeTasks(t, `
- !shell {cmd: "true", and: {notify: "{{ .signal }}"}}
`).Scoped("", nil, nil, nil, handlers)

		err := ts.Run(t.Context(), rs)
		rs.Stop()

		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		got := map[string]string{}
		for _, e := range sink.events() {
			if echo, ok := e.(events.TaskEcho); ok {
				got[echo.Host] += echo.Task
			}
		}
		if want := map[string]string{"alpha": "alpha handler", "beta": "beta handler"}; !maps.Equal(got, want) {
			t.Errorf("handlers by host = %v, want %v", got, want)
		}
	})

	t.Run("unknown name", func(t *testing.T) {
		sink := &eventSinkSpy{}
		rs := newTestRunState(t, sink, "solo")
		rs.Save("solo", map[string]any{"signal": "no such handler"})
		handlers := Tasks{echoTask("handler", "update")}.Scoped("", nil, nil, nil, nil)
		ts := mustDecodeTasks(t, `
- !shell {name: configure, cmd: "true", and: {notify: "{{ .signal }}"}}
`).Scoped("", nil, nil, nil, handlers)

		err := ts.Run(t.Context(), rs)
		rs.Stop()

		var no_hosts *NoLiveHostsError
		if !errors.As(err, &no_hosts) {
			t.Fatalf("Run = %v, want *NoLiveHostsError", err)
		}
		if no_hosts.Task != "configure" {
			t.Errorf("failed task = %q, want configure", no_hosts.Task)
		}
		if failed := taskFailedEventsFor(sink, "solo"); len(failed) != 1 || !strings.Contains(failed[0].Message, "no such handler") {
			t.Errorf("failures = %+v, want one naming the rendered notification", failed)
		}
	})

	t.Run("capture follows the handler's own blocks", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "solo")
		handlers := mustDecodeTasks(t, `
- !block
  with: {subscribe: update}
  output: {capture: 2}
  tasks:
    - !shell {cmd: printf 12345, save: handled}
`).Scoped("", nil, nil, nil, nil)
		// The last notifier's own setting differs from the handler's.
		ts := mustDecodeTasks(t, `
- !block
  output: {capture: 3}
  tasks:
    - !shell {cmd: printf 12345, save: notifier, and: {notify: update}}
`).Scoped("", nil, nil, nil, handlers)

		err := ts.Run(t.Context(), rs)
		rs.Stop()

		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		vars := rs.TaskVariables("solo", nil)
		for name, want := range map[string]string{"notifier": "123", "handled": "12"} {
			result, _ := vars[name].(map[string]any)
			if result["out"] != want {
				t.Errorf("%s = %#v, want out %q", name, vars[name], want)
			}
		}
	})
}

func TestRoleAnnouncement(t *testing.T) {
	t.Run("once across blocks and handlers", func(t *testing.T) {
		sink := &eventSinkSpy{}
		rs := newTestRunState(t, sink, "a", "b")
		handlers := Tasks{echoTask("restart", "changed")}.Scoped("web", nil, nil, nil, nil)
		ts := mustDecodeTasks(t, `
- !echo {name: none, msg: hi, with: {items: []}}
- !block
  tasks:
    - !shell {cmd: "true", and: {notify: changed}}
`).Scoped("web", nil, nil, handlers, nil)

		err := ts.Run(t.Context(), rs)
		rs.Stop()

		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		var roles, empty_banners int
		for _, event := range sink.events() {
			switch e := event.(type) {
			case events.RoleStart:
				roles++
			case events.TaskBanner:
				if e.Task == "none" {
					empty_banners++
				}
			}
		}
		if roles != 1 {
			t.Errorf("role announcements = %d, want 1", roles)
		}
		if empty_banners != 1 {
			t.Errorf("empty loop banners = %d, want 1", empty_banners)
		}
	})
}
