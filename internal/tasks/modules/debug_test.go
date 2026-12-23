package modules

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/templar"
	"github.com/smahm006/gear/internal/yamlx"
)

func decodeDebug(t *testing.T, doc string) (*Debug, error) {
	t.Helper()
	var holder struct {
		Debug *Debug `yaml:"debug"`
	}
	err := yamlx.Unmarshal("", []byte(doc), &holder)
	if err != nil {
		return nil, err
	}
	return holder.Debug, nil
}

func mustDecodeDebug(t *testing.T, doc string) *Debug {
	t.Helper()
	m, err := decodeDebug(t, doc)
	if err != nil {
		t.Fatalf("decodeDebug(%q): %v", doc, err)
	}
	return m
}

func TestDebugRejectsEmptyVarsList(t *testing.T) {
	_, err := decodeDebug(t, "debug:\n  vars: []\n")
	want := (&EmptyDebugVarsError{}).Error()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Unmarshal(vars: []) = %v, want it to contain %q", err, want)
	}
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

func TestDebugDecodesSingleAndListSelectors(t *testing.T) {
	single := mustDecodeDebug(t, "debug:\n  vars: gear_facts\n")
	if len(single.Vars) != 1 || single.Vars[0] != "gear_facts" {
		t.Fatalf("Vars = %v, want [gear_facts]", single.Vars)
	}

	list := mustDecodeDebug(t, "debug:\n  vars: [gear_facts.hostname, services.results.redis]\n")
	want := []string{"gear_facts.hostname", "services.results.redis"}
	if len(list.Vars) != len(want) || list.Vars[0] != want[0] || list.Vars[1] != want[1] {
		t.Fatalf("Vars = %v, want %v", list.Vars, want)
	}
}

func TestDebugIsPassiveAndPresents(t *testing.T) {
	m := mustDecodeDebug(t, "debug: {}\n")
	if !m.Passive() {
		t.Fatal("Passive() = false, want true - debug never touches a managed remote host")
	}
	if m.Presents() != "debug" {
		t.Fatalf("Presents() = %q, want \"debug\"", m.Presents())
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

func TestDebugExecuteBareDumpsEntireEffectiveVarMap(t *testing.T) {
	m := mustDecodeDebug(t, "debug: {}\n")
	vars := map[string]interface{}{
		"gear_facts": map[string]interface{}{"hostname": "web-01"},
		"env":        "prod",
	}
	resp, err := m.Execute(context.Background(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, vars)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Type != exchange.Validated {
		t.Fatalf("Type = %v, want Validated (unchanged by default)", resp.Type)
	}
	if resp.Presented["env"] != "prod" {
		t.Fatalf("Presented[env] = %#v, want %q", resp.Presented["env"], "prod")
	}
	facts, ok := resp.Presented["gear_facts"].(map[string]interface{})
	if !ok || facts["hostname"] != "web-01" {
		t.Fatalf("Presented[gear_facts] = %#v, want hostname=web-01", resp.Presented["gear_facts"])
	}
}

func TestDebugExecuteBareSnapshotIsImmutableFromLaterMutation(t *testing.T) {
	m := mustDecodeDebug(t, "debug: {}\n")
	vars := map[string]interface{}{"gear_facts": map[string]interface{}{"hostname": "web-01"}}
	resp, err := m.Execute(context.Background(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, vars)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	vars["gear_facts"].(map[string]interface{})["hostname"] = "mutated"
	facts := resp.Presented["gear_facts"].(map[string]interface{})
	if facts["hostname"] != "web-01" {
		t.Fatalf("Presented[gear_facts][hostname] = %v, want it unaffected by the later mutation", facts["hostname"])
	}
}

func TestDebugExecuteSelectsDottedPathsPreservingTypeAndHierarchy(t *testing.T) {
	m := mustDecodeDebug(t, "debug:\n  vars: [gear_facts.hostname, services.results.redis]\n")
	vars := map[string]interface{}{
		"gear_facts": map[string]interface{}{"hostname": "web-01"},
		"services": map[string]interface{}{
			"results": map[string]interface{}{
				"redis": map[string]interface{}{"port": int64(6379)},
			},
		},
	}
	resp, err := m.Execute(context.Background(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, vars)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Presented["gear_facts.hostname"] != "web-01" {
		t.Fatalf(`Presented["gear_facts.hostname"] = %#v, want "web-01"`, resp.Presented["gear_facts.hostname"])
	}
	redis, ok := resp.Presented["services.results.redis"].(map[string]interface{})
	if !ok || redis["port"] != int64(6379) {
		t.Fatalf(`Presented["services.results.redis"] = %#v, want map with port=6379`, resp.Presented["services.results.redis"])
	}
}

func TestDebugExecuteRejectsUndefinedPath(t *testing.T) {
	m := mustDecodeDebug(t, "debug:\n  vars: missing.path\n")
	_, err := m.Execute(context.Background(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, map[string]interface{}{})
	if err == nil {
		t.Fatal("Execute: want an error for an undefined path")
	}
	var undefined *templar.UndefinedPathError
	if !errors.As(err, &undefined) {
		t.Fatalf("Execute error = %T %v, want *templar.UndefinedPathError", err, err)
	}
}

func TestDebugExecuteRendersMsgInstead(t *testing.T) {
	m := mustDecodeDebug(t, "debug:\n  msg: 'cpu count is {{ .cpu_count }}'\n")
	vars := map[string]interface{}{"cpu_count": int64(4)}
	resp, err := m.Execute(context.Background(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, vars)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Message != "cpu count is 4" {
		t.Fatalf("Message = %q, want %q", resp.Message, "cpu count is 4")
	}
	if resp.Presented != nil {
		t.Fatalf("Presented = %#v, want nil - msg mode reports no selection", resp.Presented)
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

func TestDebugUnsupportedVerdicts(t *testing.T) {
	m := mustDecodeDebug(t, "debug: {}\n")
	conn := connection.NewAbsent()
	req := &exchange.TaskRequest{Type: exchange.Execute}
	if _, err := m.Create(context.Background(), conn, req, nil); err == nil {
		t.Fatal("Create: want an error, debug never creates")
	}
	if _, err := m.Modify(context.Background(), conn, req, nil); err == nil {
		t.Fatal("Modify: want an error, debug never modifies")
	}
	if _, err := m.Remove(context.Background(), conn, req, nil); err == nil {
		t.Fatal("Remove: want an error, debug never removes")
	}
}
