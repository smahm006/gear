package tasks

import (
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/tasks/modules"
)

// shellModule builds a *modules.Shell for a test, failing the test
// rather than returning an error - every expression here is a literal
// known to parse.
func shellModule(t *testing.T, cmd, save string) *modules.Shell {
	t.Helper()
	m, err := modules.NewShell(cmd, save, "", "")
	if err != nil {
		t.Fatalf("NewShell: %v", err)
	}
	return m
}

// TestShellSaveIsPerHostAndDoesNotLeak runs one shell task, templated
// against a variable that differs per host, across two hosts at once and
// checks save lands only in the host that produced it.
func TestShellSaveIsPerHostAndDoesNotLeak(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "alpha", "beta")
	rs.Status.HostVariables["alpha"]["label"] = "alpha-value"
	rs.Status.HostVariables["beta"]["label"] = "beta-value"

	task := &Task{Name: "save per host", Module: shellModule(t, "echo {{ .label }}", "captured")}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}

	alphaSaved, ok := rs.Status.HostVariables["alpha"]["captured"].(map[string]interface{})
	if !ok {
		t.Fatalf("alpha captured = %#v, want a saved map", rs.Status.HostVariables["alpha"]["captured"])
	}
	if !strings.Contains(alphaSaved["out"].(string), "alpha-value") {
		t.Errorf("alpha captured.out = %q, want it to contain alpha's own output", alphaSaved["out"])
	}

	betaSaved, ok := rs.Status.HostVariables["beta"]["captured"].(map[string]interface{})
	if !ok {
		t.Fatalf("beta captured = %#v, want a saved map", rs.Status.HostVariables["beta"]["captured"])
	}
	if !strings.Contains(betaSaved["out"].(string), "beta-value") {
		t.Errorf("beta captured.out = %q, want it to contain beta's own output", betaSaved["out"])
	}

	if strings.Contains(alphaSaved["out"].(string), "beta-value") {
		t.Error("alpha's saved output contains beta's value - save leaked across hosts")
	}
	if strings.Contains(betaSaved["out"].(string), "alpha-value") {
		t.Error("beta's saved output contains alpha's value - save leaked across hosts")
	}

	// Neither host's own label leaked into the other's variable map.
	if rs.Status.HostVariables["alpha"]["label"] != "alpha-value" {
		t.Errorf("alpha label = %v, want unchanged", rs.Status.HostVariables["alpha"]["label"])
	}
	if rs.Status.HostVariables["beta"]["label"] != "beta-value" {
		t.Errorf("beta label = %v, want unchanged", rs.Status.HostVariables["beta"]["label"])
	}
}

// TestShellRunsUnderBothStrategies runs the same shell task across two
// hosts under lockstep and then independent, asserting both complete
// with the command's real exit code either way.
func TestShellRunsUnderBothStrategies(t *testing.T) {
	for _, strategy := range []engine.Strategy{engine.Lockstep, engine.Independent} {
		t.Run(strategy.String(), func(t *testing.T) {
			sink := &collectSink{}
			rs := newTestRunState(t, sink, "alpha", "beta")
			rs.Status.PlayExecutionOrder = strategy

			task := &Task{Name: "run under " + strategy.String(), Module: shellModule(t, "exit 7", "")}
			if err := task.Run(t.Context(), rs); err == nil {
				t.Fatal("expected Task.Run to report both hosts failed (rc=7, default failed_when)")
			}
			if len(rs.Status.FailedHosts) != 2 {
				t.Fatalf("FailedHosts = %v, want both alpha and beta", rs.Status.FailedHosts)
			}
		})
	}
}
