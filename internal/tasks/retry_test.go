package tasks

import (
	"slices"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/tasks/modules"
)

func TestTaskRetry(t *testing.T) {
	t.Run("saves attempts", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "solo")
		task := &Task{
			Name:   "t",
			Module: &flakyModuleStub{fails: 1},
			And:    &modules.And{Retry: 5},
			Save:   "result",
		}

		err := task.Run(t.Context(), rs)
		rs.Stop()

		if err != nil {
			t.Fatalf("Task.Run: %v", err)
		}
		if _, ok := rs.Status.FailedHosts["solo"]; ok {
			t.Error("solo should not be dropped - the task eventually succeeded")
		}
		result, ok := rs.Status.HostVariables["solo"]["result"].(map[string]interface{})
		if !ok {
			t.Fatalf("saved result = %#v, want a map", rs.Status.HostVariables["solo"]["result"])
		}
		if result["failed"] != false {
			t.Errorf("result[failed] = %v, want false", result["failed"])
		}
		if result["attempts"] != 2 {
			t.Errorf("result[attempts] = %v, want 2 (1 failure then success)", result["attempts"])
		}
	})

	t.Run("passes retry and delay", func(t *testing.T) {
		and := &modules.And{Retry: 5, Delay: 10}

		retries, delay, _ := retryPolicy(and)

		if retries != 5 {
			t.Errorf("retries = %d, want 5", retries)
		}
		if delay != 10*time.Second {
			t.Errorf("delay = %v, want 10s", delay)
		}
	})
}

func TestSensitiveRetries(t *testing.T) {
	for _, tt := range []struct {
		name string
		// succeeds is the attempt that exits zero.
		succeeds int
	}{
		{name: "final success", succeeds: 2},
		{name: "exhausted", succeeds: 3},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sink := &eventSinkSpy{}
			rs := newTestRunState(t, sink, "localhost")
			rs.Status.HostVariables["localhost"]["dir"] = t.TempDir()
			rs.Status.HostVariables["localhost"]["succeeds"] = tt.succeeds
			// Each attempt prints a different value and exits by its number.
			ts := mustDecodeTasks(t, `
- !shell
  cmd: 'echo x >> {{ .dir }}/n; n=$(wc -l < {{ .dir }}/n); echo attempt-$n; test $n -ge {{ .succeeds }}'
  output: {sensitive: true}
  and: {retry: 1, delay: 0, errors: ignore}
  save: result
- !echo {msg: "attempt-1 then {{ .result.out }}"}
`).Scoped("", nil, nil, nil, nil)

			err := ts.Run(t.Context(), rs)
			rs.Stop()

			if err != nil {
				t.Fatal(err)
			}
			result, _ := rs.Runtime["localhost"]["result"].(map[string]any)
			if result["failed"] != (tt.succeeds > 2) || result["out"] != "attempt-2\n" || result["attempts"] != 2 {
				t.Errorf("saved result = %v, want the second attempt with failed=%t", result, tt.succeeds > 2)
			}
			var messages []string
			var commands int
			for _, event := range sink.events() {
				switch e := event.(type) {
				case events.TaskEcho:
					messages = append(messages, e.Message)
				case events.TaskStatus:
					commands++
					if e.Stdout != "" {
						t.Error("successful attempt published sensitive stdout")
					}
				case events.TaskFailed:
					commands++
					if e.Stdout != "" || !e.Ignored {
						t.Error("failed attempt exposed stdout or lost its ignored status")
					}
				}
			}
			if commands != 1 {
				t.Errorf("published %d command outcomes, want only the final attempt", commands)
			}
			// The first attempt's value was discarded, so it stays unmasked.
			if want := []string{"attempt-1 then ********\n"}; !slices.Equal(messages, want) {
				t.Errorf("messages = %q, want %q", messages, want)
			}
		})
	}
}
