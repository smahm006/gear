package render

import (
	"bytes"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/secrets"
)

func TestJSONLRecords(t *testing.T) {
	t.Run("every event kind", func(t *testing.T) {
		start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		rc := 0
		records := []struct {
			name  string
			event events.Event
			want  line
		}{
			{
				name:  "playbook start",
				event: events.PlaybookStart{Playbook: "site.yml"},
				want:  line{Kind: "playbook_start", Playbook: "site.yml"},
			},
			{
				name:  "play start",
				event: events.PlayStart{Play: "web"},
				want:  line{Kind: "play_start", Playbook: "site.yml", Play: "web"},
			},
			{
				name:  "first role start",
				event: events.RoleStart{Role: "first"},
				want:  line{Kind: "role_start", Playbook: "site.yml", Play: "web", Role: "first"},
			},
			{
				name:  "second role start",
				event: events.RoleStart{Role: "second"},
				want:  line{Kind: "role_start", Playbook: "site.yml", Play: "web", Role: "second"},
			},
			{
				name:  "task banner",
				event: events.TaskBanner{Role: "second", Task: "install nginx"},
				want:  line{Kind: "task_banner", Playbook: "site.yml", Play: "web", Role: "second", Task: "install nginx"},
			},
			{
				name:  "notification preview",
				event: events.NotificationPreview{Host: "a", Name: "reload", Potential: true},
				want:  line{Kind: "notification_preview", Playbook: "site.yml", Play: "web", Host: "a", Message: "reload", Potential: true},
			},
			{
				name:  "check status",
				event: events.TaskCheckStatus{Host: "h1", Verdict: events.CheckWouldExecute, Potential: true},
				want:  line{Kind: "task_check_status", Playbook: "site.yml", Play: "web", Host: "h1", Verdict: "would_execute", Potential: true},
			},
			{
				name: "status of an earlier role",
				event: events.TaskStatus{
					Host: "slow", Role: "first", Task: "install nginx", Verdict: events.VerdictChanged,
					Changes: []string{"mode"}, Command: "touch /tmp/x", RC: 0,
				},
				want: line{
					Kind: "task_status", Playbook: "site.yml", Play: "web", Host: "slow", Role: "first", Task: "install nginx",
					Verdict: "changed", Changes: []string{"mode"}, Command: "touch /tmp/x", RC: &rc,
				},
			},
			{
				name:  "skipped status outside a role",
				event: events.TaskStatus{Host: "fast", Task: "post", Verdict: events.VerdictSkipped},
				want:  line{Kind: "task_status", Playbook: "site.yml", Play: "web", Host: "fast", Task: "post", Verdict: "skipped"},
			},
			{
				name:  "echo",
				event: events.TaskEcho{Host: "h1", Message: "hi"},
				want:  line{Kind: "task_echo", Playbook: "site.yml", Play: "web", Host: "h1", Message: "hi", Verdict: "ok"},
			},
			{
				name:  "debug",
				event: events.TaskDebug{Host: "h1", Vars: map[string]any{"env": "prod"}},
				want:  line{Kind: "task_debug", Playbook: "site.yml", Play: "web", Host: "h1", Verdict: "ok", Vars: map[string]any{"env": "prod"}},
			},
			{
				name:  "ignored failure",
				event: events.TaskFailed{Host: "h1", Message: "boom", Ignored: true},
				want:  line{Kind: "task_failed", Playbook: "site.yml", Play: "web", Host: "h1", Message: "boom", Ignored: true},
			},
			{
				name:  "connection failure",
				event: events.HostConnectFailed{Host: "h1", Err: errors.New("dial tcp: refused")},
				want:  line{Kind: "host_connect_failed", Playbook: "site.yml", Play: "web", Host: "h1", Error: "dial tcp: refused"},
			},
			{
				name:  "warning",
				event: events.Warning{Message: "duplicate variable"},
				want:  line{Kind: "warning", Playbook: "site.yml", Play: "web", Message: "duplicate variable"},
			},
			{
				name:  "summary",
				event: events.Summary{Counts: map[string]events.HostCounts{"h1": {Changed: 1, Potential: 1}}},
				want:  line{Kind: "summary", Playbook: "site.yml", Counts: map[string]events.HostCounts{"h1": {Changed: 1, Potential: 1}}},
			},
		}
		var buf bytes.Buffer
		sink := NewJSONL(&buf, "run-123", start, 1)

		for i, record := range records {
			sink.Handle(events.Envelope{Time: start.Add(time.Duration(i) * time.Second), Event: record.event})
		}

		lines := parseLines(t, &buf)
		if len(lines) != len(records) {
			t.Fatalf("got %d lines, want %d", len(lines), len(records))
		}
		for i, record := range records {
			want := record.want
			want.RunID = "run-123"
			want.Time = start.Add(time.Duration(i) * time.Second)
			want.Elapsed = float64(i)
			if !reflect.DeepEqual(lines[i], want) {
				t.Errorf("%s record = %+v, want %+v", record.name, lines[i], want)
			}
		}
	})

	t.Run("masking keeps field names", func(t *testing.T) {
		registry := secrets.NewRegistry()
		registry.Register("host")
		bus := events.New(registry)
		var buf bytes.Buffer
		bus.Subscribe(NewJSONL(&buf, "run", time.Now(), 1))

		bus.Publish(events.TaskEcho{Host: "host", Message: "host"})
		bus.Close()
		bus.Run()

		if raw := buf.String(); !strings.Contains(raw, `"host":"********"`) || !strings.Contains(raw, `"message":"********"`) {
			t.Errorf("record = %s, want masked values under intact field names", raw)
		}
	})

	t.Run("values JSON cannot represent", func(t *testing.T) {
		var buf bytes.Buffer
		sink := NewJSONL(&buf, "run", time.Now(), 1)
		event := events.TaskDebug{Host: "web", Vars: map[string]any{
			"limit": math.Inf(1),
			"ports": []any{map[any]any{80: "http"}},
		}}

		sink.Handle(events.Envelope{Time: time.Now(), Event: event})

		lines := parseLines(t, &buf)
		if len(lines) != 1 {
			t.Fatalf("got %d lines, want the debug event kept", len(lines))
		}
		want := map[string]any{"limit": "+Inf", "ports": []any{map[string]any{"80": "http"}}}
		if !reflect.DeepEqual(lines[0].Vars, want) {
			t.Errorf("vars = %v, want %v", lines[0].Vars, want)
		}
	})
}

func TestControlOutput(t *testing.T) {
	stream := []events.Event{
		events.PlayStart{Play: "deploy"},
		events.TaskBanner{Role: "web", Task: "inspect", Debug: true},
		events.TaskBanner{Role: "db", Task: "announce"},
		events.TaskEcho{Host: "fast", Role: "db", Task: "announce", Iteration: 1, Message: "ready"},
		events.TaskDebug{Host: "slow", Role: "web", Task: "inspect", Iteration: 2, Vars: map[string]any{"enabled": true, "env": "prod"}},
		events.TaskDebug{Host: "slow", Role: "web", Task: "inspect", Iteration: 3, Message: "cpu count is 4"},
	}
	t.Run("masked debug", func(t *testing.T) {
		registry := secrets.NewRegistry()
		registry.Register("demo-token")
		bus := events.New(registry)
		var plain, log bytes.Buffer
		bus.Subscribe(NewPlain(&plain, &plain, 1))
		bus.Subscribe(NewJSONL(&log, "review", time.Time{}, 1))
		saved := map[string]any{"password": "demo-token"}

		bus.Publish(events.TaskDebug{Host: "h1", Vars: saved})
		bus.Close()
		bus.Run()

		if want := "  h1: DEBUG\n    password: ********\n"; plain.String() != want {
			t.Errorf("plain output = %q, want %q", plain.String(), want)
		}
		if got := parseLines(t, &log)[0].Vars["password"]; got != "********" {
			t.Errorf("JSONL password = %v, want it masked", got)
		}
		if saved["password"] != "demo-token" {
			t.Errorf("publisher value = %v, want the original", saved["password"])
		}
	})
	for _, tc := range []struct {
		name  string
		level int
	}{
		{name: "level 0", level: 0},
		{name: "level 1", level: 1},
		{name: "level 3", level: 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			sink := NewJSONL(&buf, "review", time.Time{}, tc.level)

			plain := renderEvents(t, tc.level, stream...)
			for _, event := range stream {
				sink.Handle(events.Envelope{Event: event})
			}

			lines := parseLines(t, &buf)
			if !strings.Contains(plain, "fast [iteration 1]: ready") {
				t.Errorf("plain output missing echo: %q", plain)
			}
			if tc.level == 0 {
				for _, hidden := range []string{"inspect", "DEBUG", "enabled", "env: prod", "cpu count is 4"} {
					if strings.Contains(plain, hidden) {
						t.Errorf("plain output = %q, want no %q", plain, hidden)
					}
				}
				if len(lines) != 3 || lines[2].Kind != "task_echo" || lines[2].Message != "ready" {
					t.Errorf("JSONL = %+v, want only play, echo banner and echo", lines)
				}
				return
			}
			for _, want := range []string{"TASK [inspect]", "slow [web/inspect] [iteration 2]: DEBUG", "enabled: true", "env: prod", "cpu count is 4"} {
				if !strings.Contains(plain, want) {
					t.Errorf("plain output = %q, want %q", plain, want)
				}
			}
			if len(lines) != 6 {
				t.Fatalf("JSONL = %+v, want six records", lines)
			}
			echo, vars, message := lines[3], lines[4], lines[5]
			if echo.Kind != "task_echo" || echo.Play != "deploy" || echo.Host != "fast" || echo.Role != "db" || echo.Task != "announce" || echo.Iteration != 1 {
				t.Errorf("echo record lost context: %+v", echo)
			}
			if vars.Kind != "task_debug" || vars.Play != "deploy" || vars.Host != "slow" || vars.Role != "web" || vars.Task != "inspect" || vars.Iteration != 2 {
				t.Errorf("debug record lost context: %+v", vars)
			}
			if want := map[string]any{"enabled": true, "env": "prod"}; !reflect.DeepEqual(vars.Vars, want) {
				t.Errorf("debug vars = %v, want %v", vars.Vars, want)
			}
			if message.Kind != "task_debug" || message.Message != "cpu count is 4" {
				t.Errorf("debug message record = %+v, want the message", message)
			}
		})
	}
}
