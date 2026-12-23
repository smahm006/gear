package tasks

import (
	"testing"

	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/tasks/exchange"
)

// TestPassiveModuleDispatchesUnderCheckMode proves D38's other half for
// control modules: --check still calls the module's write method and
// reports the real outcome, not a synthesised preview.
func TestPassiveModuleDispatchesUnderCheckMode(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")
	rs.ParsedFlags.CheckMode = true

	m := &passiveModule{verdict: exchange.NeedsModification, resp: exchange.Modified}
	task := &Task{Name: "set x", Module: m}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}
	rs.Stop()

	var statuses, previews int
	for _, e := range sink.events() {
		switch ev := e.(type) {
		case events.TaskStatus:
			statuses++
			if ev.Verdict != events.VerdictChanged {
				t.Fatalf("TaskStatus.Verdict = %v, want VerdictChanged - the module really ran", ev.Verdict)
			}
		case events.TaskCheckStatus:
			previews++
		}
	}
	if statuses != 1 || previews != 0 {
		t.Fatalf("statuses=%d previews=%d, want 1/0 - a passive module's result is real, not a preview", statuses, previews)
	}
}

// TestGearCheckModeVarBoundInBothModes proves gear_check_mode (D38) is
// always present as a boolean, in a normal run as much as under --check.
func TestGearCheckModeVarBoundInBothModes(t *testing.T) {
	for _, checkMode := range []bool{false, true} {
		sink := &collectSink{}
		rs := newTestRunState(t, sink, "localhost")
		rs.ParsedFlags.CheckMode = checkMode

		recorder := &recordingModule{}
		task := &Task{Name: "whoami", Module: recorder}
		if err := task.Run(t.Context(), rs); err != nil {
			t.Fatalf("checkMode=%v: Task.Run: %v", checkMode, err)
		}
		if len(recorder.queried) != 1 {
			t.Fatalf("checkMode=%v: module queried %d times, want 1", checkMode, len(recorder.queried))
		}
		if got := recorder.queried[0]["gear_check_mode"]; got != checkMode {
			t.Fatalf("checkMode=%v: vars[gear_check_mode] = %v, want %v", checkMode, got, checkMode)
		}
	}
}

func TestDiscoveryInBothModes(t *testing.T) {
	stubDiscovery(t)
	for _, tc := range []struct {
		name  string
		check bool
	}{
		{name: "apply"}, {name: "check", check: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rs := newTestRunState(t, &collectSink{}, "localhost")
			rs.ParsedFlags.CheckMode = tc.check
			ts := mustDecodeTasks(t, "- !facts {gather: hostname, save: result}")
			if err := ts.Run(t.Context(), rs); err != nil {
				t.Fatal(err)
			}
			vars := rs.Status.HostVariables["localhost"]
			facts, _ := vars["gear_facts"].(map[string]any)
			result, _ := vars["result"].(map[string]any)
			if facts["hostname"] != "web01" || result["hostname"] != "web01" || result["changed"] != false {
				t.Errorf("facts = %v, result = %v, want unchanged discovery of web01", facts, result)
			}
		})
	}
}
