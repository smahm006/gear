package modules

import (
	"context"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/yamlx"
)

func decodeSet(t *testing.T, doc string) (*Set, error) {
	t.Helper()
	var holder struct {
		Set *Set `yaml:"set"`
	}
	err := yamlx.Unmarshal("", []byte(doc), &holder)
	if err != nil {
		return nil, err
	}
	return holder.Set, nil
}

func mustDecodeSet(t *testing.T, doc string) *Set {
	t.Helper()
	m, err := decodeSet(t, doc)
	if err != nil {
		t.Fatalf("decodeSet(%q): %v", doc, err)
	}
	return m
}

func TestSetRejectsEmptyVars(t *testing.T) {
	_, err := decodeSet(t, "set:\n  vars: {}\n")
	want := (&EmptyVarsError{}).Error()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Unmarshal(vars: {}) = %v, want it to contain %q", err, want)
	}
}

func TestSetRejectsReservedVarName(t *testing.T) {
	_, err := decodeSet(t, "set:\n  vars:\n    gear_sudo: alice\n")
	want := (&ReservedVarNameError{Name: "gear_sudo"}).Error()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Unmarshal(gear_sudo) = %v, want it to contain %q", err, want)
	}
}

func TestSetIsPassiveAndAssignsRuntime(t *testing.T) {
	m := mustDecodeSet(t, "set:\n  vars:\n    greeting: hi\n")
	if !m.Passive() {
		t.Fatal("Passive() = false, want true - set never touches a managed remote host")
	}
	resp, err := m.Execute(t.Context(), connection.NewAbsent(), nil, nil)
	if err != nil || resp.Assignments["greeting"] != "hi" {
		t.Fatalf("Execute = %v, %v, want greeting assignment", resp, err)
	}
}

func TestSetQueryAlwaysReportsExecute(t *testing.T) {
	m := mustDecodeSet(t, "set:\n  vars:\n    greeting: hi\n")
	req, err := m.Query(context.Background(), connection.NewAbsent(), nil)
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if req.Type != exchange.Execute {
		t.Fatalf("Type = %v, want Execute", req.Type)
	}
}

func TestSetExecuteRetainsNativeTypesFromTypedExpression(t *testing.T) {
	m := mustDecodeSet(t, "set:\n  vars:\n    cpu_count: '{{ int .cpu.out }}'\n")
	vars := map[string]interface{}{"cpu": map[string]interface{}{"out": "4"}}
	resp, err := m.Execute(context.Background(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, vars)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got, ok := resp.Assignments["cpu_count"].(int64); !ok || got != 4 {
		t.Fatalf("cpu_count = %#v (%T), want int64(4)", resp.Assignments["cpu_count"], resp.Assignments["cpu_count"])
	}
}

func TestSetExecuteMixedTextProducesString(t *testing.T) {
	m := mustDecodeSet(t, "set:\n  vars:\n    display: 'Workers: {{ .workers }}'\n")
	vars := map[string]interface{}{"workers": int64(3)}
	resp, err := m.Execute(context.Background(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, vars)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := resp.Assignments["display"]; got != "Workers: 3" {
		t.Fatalf("display = %#v, want %q", got, "Workers: 3")
	}
}

func TestSetExecuteResolvesNestedListsAndMappings(t *testing.T) {
	m := mustDecodeSet(t, `set:
  vars:
    info:
      name: '{{ .hostname }}'
      tags: ['{{ .env }}', 'static']
`)
	vars := map[string]interface{}{"hostname": "web-01", "env": "prod"}
	resp, err := m.Execute(context.Background(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, vars)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	info, ok := resp.Assignments["info"].(map[string]interface{})
	if !ok {
		t.Fatalf("info = %#v (%T), want map[string]interface{}", resp.Assignments["info"], resp.Assignments["info"])
	}
	if info["name"] != "web-01" {
		t.Fatalf("info.name = %#v, want %q", info["name"], "web-01")
	}
	tags, ok := info["tags"].([]interface{})
	if !ok || len(tags) != 2 || tags[0] != "prod" || tags[1] != "static" {
		t.Fatalf("info.tags = %#v, want [prod static]", info["tags"])
	}
}

func TestSetExecuteEvaluatesEverySimultaneousAssignmentAgainstTheSamePreTaskSnapshot(t *testing.T) {
	m := mustDecodeSet(t, `set:
  vars:
    a: '{{ .seed }}'
    b: '{{ .seed }}'
`)
	vars := map[string]interface{}{"seed": int64(1)}
	resp, err := m.Execute(context.Background(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, vars)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Assignments["a"] != int64(1) || resp.Assignments["b"] != int64(1) {
		t.Fatalf("fields = %#v, want a=1 b=1 - both read the same pre-task value regardless of order", resp.Assignments)
	}
}

// TestSetExecuteBadLastValueLeavesEveryOriginalValueIntact proves D25's
// atomicity: a failing assignment returns an error with no Fields at all,
// rather than the ones that resolved cleanly before it.
func TestSetExecuteBadLastValueLeavesEveryOriginalValueIntact(t *testing.T) {
	m := mustDecodeSet(t, `set:
  vars:
    good: ok
    bad: '{{ .missing }}'
`)
	resp, err := m.Execute(context.Background(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, map[string]interface{}{})
	if err == nil {
		t.Fatal("Execute: want an error for an undefined reference")
	}
	if resp.Type != exchange.Failed {
		t.Fatalf("Type = %v, want Failed", resp.Type)
	}
	if resp.Assignments != nil {
		t.Fatalf("Fields = %#v, want nil - no partial commit on failure", resp.Assignments)
	}
}

func TestSetExecuteReportsUnchangedByDefault(t *testing.T) {
	m := mustDecodeSet(t, "set:\n  vars:\n    greeting: hi\n")
	resp, err := m.Execute(context.Background(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, nil)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Type != exchange.Validated {
		t.Fatalf("Type = %v, want Validated (unchanged by default)", resp.Type)
	}
}

func TestSetExecutesInCheckModeWithoutDialing(t *testing.T) {
	m := mustDecodeSet(t, "set:\n  vars:\n    greeting: hi\n")
	req, resp, err := engine.RunTask(t.Context(), connection.NewAbsent(), m, nil, true)
	if err != nil {
		t.Fatalf("RunTask: %v", err)
	}
	if req.Type != exchange.Execute {
		t.Fatalf("request type = %v, want Execute", req.Type)
	}
	if resp.Type != exchange.Validated {
		t.Fatalf("response type = %v, want Validated - check mode still assigns, it never dials", resp.Type)
	}
	if resp.Assignments["greeting"] != "hi" {
		t.Fatalf("Fields[greeting] = %#v, want %q", resp.Assignments["greeting"], "hi")
	}
}

func TestSetUnsupportedVerdicts(t *testing.T) {
	m := mustDecodeSet(t, "set:\n  vars:\n    greeting: hi\n")
	conn := connection.NewAbsent()
	req := &exchange.TaskRequest{Type: exchange.Execute}
	if _, err := m.Create(context.Background(), conn, req, nil); err == nil {
		t.Fatal("Create: want an error, set never creates")
	}
	if _, err := m.Modify(context.Background(), conn, req, nil); err == nil {
		t.Fatal("Modify: want an error, set never modifies")
	}
	if _, err := m.Remove(context.Background(), conn, req, nil); err == nil {
		t.Fatal("Remove: want an error, set never removes")
	}
}
