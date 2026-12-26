package events

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/secrets"
)

func TestBus(t *testing.T) {
	t.Run("every sink receives the same order", func(t *testing.T) {
		bus := New(secrets.NewRegistry())
		a := &sinkSpy{}
		b := &sinkSpy{}
		bus.Subscribe(a)
		bus.Subscribe(b)
		sequence := []Event{
			PlaybookStart{Playbook: "site.yml"},
			PlayStart{Play: "web"},
			TaskBanner{Task: "install nginx"},
			TaskStatus{Host: "h1", Task: "install nginx", Verdict: VerdictChanged},
			Summary{Counts: map[string]HostCounts{"h1": {Changed: 1}}},
		}

		for _, e := range sequence {
			bus.Publish(e)
		}
		bus.Close()
		bus.Run()

		if !reflect.DeepEqual(a.events, sequence) {
			t.Errorf("sink a got %#v, want %#v", a.events, sequence)
		}
		if !reflect.DeepEqual(b.events, sequence) {
			t.Errorf("sink b got %#v, want %#v", b.events, sequence)
		}
	})
}

func TestEventSanitization(t *testing.T) {
	t.Run("queued copies", func(t *testing.T) {
		registry := secrets.NewRegistry()
		registry.Register("demo-token")
		bus := New(registry)
		predicted := true
		changes := []string{"set demo-token"}
		vars := map[string]any{
			"demo-token": map[any]any{80: []string{"demo-token"}, "demo-token": "x"},
			"********":   "kept",
			"port":       22,
		}
		dial := errors.New("dial demo-token")
		stream := []Event{
			PlaybookStart{Playbook: "demo-token.yml"},
			PlayStart{Play: "demo-token"},
			RoleStart{Role: "demo-token"},
			TaskBanner{Role: "demo-token", Task: "demo-token"},
			TaskCheckStatus{Host: "demo-token", Message: "demo-token", Changes: changes, PredictedChange: &predicted},
			TaskStatus{Host: "demo-token", Command: "echo demo-token", Stdout: "demo-token", Changes: changes},
			TaskFailed{Task: "demo-token", Message: "demo-token", Command: "demo-token", Stdout: "demo-token"},
			TaskEcho{Message: "demo-token"},
			TaskDebug{Message: "demo-token", Vars: vars},
			HostConnectFailed{Host: "demo-token", Err: dial},
			Warning{Message: "demo-token"},
			NotificationPreview{Host: "demo-token", Name: "demo-token"},
			Summary{Counts: map[string]HostCounts{"demo-token": {OK: 1}}},
		}

		for _, e := range stream {
			bus.Publish(e)
		}
		bus.Close()

		var queued int
		for d := range bus.ch {
			queued++
			text := fmt.Sprintf("%+v", d.env.Event)
			switch e := d.env.Event.(type) {
			case HostConnectFailed:
				text += e.Err.Error()
				if errors.Is(e.Err, dial) {
					t.Error("masked error still unwraps to the original")
				}
			case TaskCheckStatus:
				*e.PredictedChange = false
			case TaskDebug:
				want := map[string]any{
					"********":     "kept",
					"******** (2)": map[any]any{80: []any{"********"}, "********": "x"},
					"port":         22,
				}
				if !reflect.DeepEqual(e.Vars, want) {
					t.Errorf("vars = %#v, want %#v", e.Vars, want)
				}
			}
			if strings.Contains(text, "demo-token") {
				t.Errorf("queued %T leaks: %s", d.env.Event, text)
			}
		}
		if queued != len(stream) {
			t.Fatalf("queued %d events, want %d", queued, len(stream))
		}
		nested := vars["demo-token"].(map[any]any)
		if changes[0] != "set demo-token" || !predicted || nested["demo-token"] != "x" || nested[80].([]string)[0] != "demo-token" {
			t.Errorf("publisher data mutated: %v %v %v", changes, predicted, vars)
		}
	})

	t.Run("stderr stays raw", func(t *testing.T) {
		registry := secrets.NewRegistry()
		registry.Register("demo-token")
		bus := New(registry)
		sink := &sinkSpy{}
		bus.Subscribe(sink)

		bus.Publish(TaskStatus{Stderr: "demo-token"})
		bus.Publish(TaskFailed{Stderr: "demo-token"})
		bus.Close()
		bus.Run()

		want := []Event{TaskStatus{Stderr: "demo-token"}, TaskFailed{Stderr: "demo-token"}}
		if !reflect.DeepEqual(sink.events, want) {
			t.Errorf("events = %#v, want %#v", sink.events, want)
		}
	})

	t.Run("colliding summary hosts", func(t *testing.T) {
		registry := secrets.NewRegistry()
		registry.Register("web1")
		registry.Register("web2")
		bus := New(registry)
		sink := &sinkSpy{}
		bus.Subscribe(sink)

		bus.Publish(TaskStatus{Host: "web1", Verdict: VerdictOK})
		bus.Publish(TaskStatus{Host: "web2", Verdict: VerdictChanged})
		bus.Publish(TaskStatus{Host: "web2", Verdict: VerdictChanged})
		bus.Close()
		bus.RunWithSummary()

		want := Summary{Counts: map[string]HostCounts{"********": {OK: 1}, "******** (2)": {Changed: 2}}}
		if got := sink.events[len(sink.events)-1]; !reflect.DeepEqual(got, want) {
			t.Errorf("summary = %#v, want %#v", got, want)
		}
	})
}

func TestRunWithSummary(t *testing.T) {
	t.Run("drains and counts every outcome", func(t *testing.T) {
		bus := New(secrets.NewRegistry())
		sink := &sinkSpy{}
		bus.Subscribe(sink)
		outcomes := []Event{
			// Host a: ok 1, changed 2, failed 3, skipped 4, potential 5.
			TaskCheckStatus{Host: "a", Verdict: CheckMatched},
			TaskCheckStatus{Host: "a", Verdict: CheckNeedsCreation},
			TaskStatus{Host: "a", Verdict: VerdictChanged},
			TaskFailed{Host: "a", Ignored: true},
			TaskFailed{Host: "a"},
			TaskStatus{Host: "a", Verdict: VerdictFailed},
			TaskCheckStatus{Host: "a", Verdict: CheckWouldExecute},
			TaskStatus{Host: "a", Verdict: VerdictSkipped},
			TaskStatus{Host: "a", Verdict: VerdictSkipped},
			TaskStatus{Host: "a", Verdict: VerdictSkipped},
			TaskCheckStatus{Host: "a", Verdict: CheckWouldExecute, Potential: true},
			TaskStatus{Host: "a", Verdict: VerdictPotential},
			TaskStatus{Host: "a", Verdict: VerdictPotential},
			TaskStatus{Host: "a", Verdict: VerdictPotential},
			TaskStatus{Host: "a", Verdict: VerdictPotential},
			// Host b: ok 5, changed 4, failed 1, skipped 3, potential 2.
			HostConnectFailed{Host: "b"},
			TaskStatus{Host: "b", Verdict: VerdictOK},
			TaskStatus{Host: "b", Verdict: VerdictOK},
			TaskStatus{Host: "b", Verdict: VerdictOK},
			TaskStatus{Host: "b", Verdict: VerdictOK},
			TaskStatus{Host: "b", Verdict: VerdictOK},
			TaskStatus{Host: "b", Verdict: VerdictChanged},
			TaskStatus{Host: "b", Verdict: VerdictChanged},
			TaskStatus{Host: "b", Verdict: VerdictChanged},
			TaskStatus{Host: "b", Verdict: VerdictChanged},
			TaskStatus{Host: "b", Verdict: VerdictSkipped},
			TaskStatus{Host: "b", Verdict: VerdictSkipped},
			TaskStatus{Host: "b", Verdict: VerdictSkipped},
			TaskStatus{Host: "b", Verdict: VerdictPotential},
			TaskStatus{Host: "b", Verdict: VerdictPotential},
		}
		for _, e := range outcomes {
			bus.Publish(e)
		}
		bus.Close()

		bus.RunWithSummary()

		if len(sink.events) != len(outcomes)+1 {
			t.Fatalf("sink got %d events, want %d outcomes and a summary", len(sink.events), len(outcomes))
		}
		summary, ok := sink.events[len(outcomes)].(Summary)
		if !ok {
			t.Fatalf("last event = %#v, want a Summary", sink.events[len(outcomes)])
		}
		want := map[string]HostCounts{
			"a": {OK: 1, Changed: 2, Failed: 3, Skipped: 4, Potential: 5},
			"b": {OK: 5, Changed: 4, Failed: 1, Skipped: 3, Potential: 2},
		}
		if len(summary.Counts) != len(want) {
			t.Errorf("summary hosts = %v, want %v", summary.Counts, want)
		}
		for host, counts := range want {
			if got := summary.Counts[host]; got != counts {
				t.Errorf("host %s counts = %+v, want %+v", host, got, counts)
			}
		}
	})
}
