package modules

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/templatex"
)

func TestDebugDecoding(t *testing.T) {
	t.Run("empty list", func(t *testing.T) {
		want := (&EmptyDebugVarsError{}).Error()

		_, err := decodeDebug(t, "debug:\n  vars: []\n")

		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("decodeDebug(vars: []) = %v, want it to contain %q", err, want)
		}
	})
}

func TestDebugExecute(t *testing.T) {
	t.Run("snapshot", func(t *testing.T) {
		m := mustDecodeDebug(t, "debug: {}\n")
		facts := map[string]interface{}{"hostname": "web-01"}
		vars := map[string]interface{}{"gear_facts": facts, "env": "prod"}

		resp, err := m.Execute(t.Context(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, vars)

		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		facts["hostname"] = "mutated"
		if resp.Type != exchange.Validated {
			t.Errorf("Type = %v, want Validated", resp.Type)
		}
		if resp.Presented["env"] != "prod" {
			t.Errorf("Presented[env] = %#v, want %q", resp.Presented["env"], "prod")
		}
		got, ok := resp.Presented["gear_facts"].(map[string]interface{})
		if !ok || got["hostname"] != "web-01" {
			t.Errorf("Presented[gear_facts] = %#v, want hostname=web-01", resp.Presented["gear_facts"])
		}
	})

	t.Run("dotted paths", func(t *testing.T) {
		m := mustDecodeDebug(t, "debug:\n  vars: [gear_facts.hostname, services.results.redis]\n")
		redis := map[string]interface{}{"port": int64(6379)}
		vars := map[string]interface{}{
			"gear_facts": map[string]interface{}{"hostname": "web-01"},
			"services":   map[string]interface{}{"results": map[string]interface{}{"redis": redis}},
		}

		resp, err := m.Execute(t.Context(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, vars)

		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		redis["port"] = 0
		if want := []string{"gear_facts.hostname", "services.results.redis"}; !slices.Equal(m.Vars, want) {
			t.Errorf("Vars = %v, want %v", m.Vars, want)
		}
		if resp.Presented["gear_facts.hostname"] != "web-01" {
			t.Errorf(`Presented["gear_facts.hostname"] = %#v, want "web-01"`, resp.Presented["gear_facts.hostname"])
		}
		got, ok := resp.Presented["services.results.redis"].(map[string]interface{})
		if !ok || got["port"] != int64(6379) {
			t.Errorf(`Presented["services.results.redis"] = %#v, want map with port=6379`, resp.Presented["services.results.redis"])
		}
	})

	t.Run("undefined path", func(t *testing.T) {
		m := mustDecodeDebug(t, "debug:\n  vars: missing.path\n")

		resp, err := m.Execute(t.Context(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, map[string]interface{}{})

		var undefined *templatex.UndefinedPathError
		if !errors.As(err, &undefined) {
			t.Fatalf("Execute = %v, want *templatex.UndefinedPathError", err)
		}
		if resp != nil {
			t.Errorf("response = %+v, want none so no debug event can be built", resp)
		}
		if want := []string{"missing.path"}; !slices.Equal(m.Vars, want) {
			t.Errorf("Vars = %v, want %v", m.Vars, want)
		}
	})

	t.Run("message", func(t *testing.T) {
		m := mustDecodeDebug(t, "debug:\n  msg: 'cpu count is {{ .cpu_count }}'\n")
		vars := map[string]interface{}{"cpu_count": int64(4)}

		resp, err := m.Execute(t.Context(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, vars)

		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if resp.Message != "cpu count is 4" {
			t.Errorf("Message = %q, want %q", resp.Message, "cpu count is 4")
		}
		if resp.Presented != nil {
			t.Errorf("Presented = %v, want nil for a message", resp.Presented)
		}
	})
}

func TestDebugRejectsInvalidVarsShape(t *testing.T) {
	_, err := decodeDebug(t, "debug:\n  vars: {a: b}\n")
	want := (&InvalidDebugVarsError{}).Error()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Unmarshal(vars: {a: b}) = %v, want it to contain %q", err, want)
	}
}

func TestDebugRejectsSimultaneousVarsAndMsg(t *testing.T) {
	_, err := decodeDebug(t, "debug:\n  vars: gear_facts\n  msg: hi\n")
	want := (&MutuallyExclusiveDebugArgsError{}).Error()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Unmarshal(vars+msg) = %v, want it to contain %q", err, want)
	}
}

func TestDebugIsPassive(t *testing.T) {
	m := mustDecodeDebug(t, "debug: {}\n")
	if !engine.Passive(m) {
		t.Fatal("engine did not recognize passive module")
	}
}

func TestDebugQueryAlwaysReportsExecute(t *testing.T) {
	m := mustDecodeDebug(t, "debug: {}\n")
	req, err := m.Query(context.Background(), connection.NewAbsent(), nil)
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if req.Type != exchange.Execute {
		t.Fatalf("Type = %v, want Execute", req.Type)
	}
}

func TestDebugExecutesInCheckModeWithoutDialing(t *testing.T) {
	m := mustDecodeDebug(t, "debug: {}\n")
	vars := map[string]interface{}{"env": "prod"}
	req, resp, err := engine.RunTask(t.Context(), connection.NewAbsent(), m, vars, true)
	if err != nil {
		t.Fatalf("RunTask: %v", err)
	}
	if req.Type != exchange.Execute {
		t.Fatalf("request type = %v, want Execute", req.Type)
	}
	if resp.Type != exchange.Validated {
		t.Fatalf("response type = %v, want Validated - check mode still inspects, it never dials", resp.Type)
	}
	if resp.Presented["env"] != "prod" {
		t.Fatalf("Presented[env] = %#v, want %q", resp.Presented["env"], "prod")
	}
}
