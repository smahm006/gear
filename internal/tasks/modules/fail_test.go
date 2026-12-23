package modules

import (
	"context"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/yamlx"
)

func decodeFail(t *testing.T, doc string) (*Fail, error) {
	t.Helper()
	var holder struct {
		Fail *Fail `yaml:"fail"`
	}
	err := yamlx.Unmarshal("", []byte(doc), &holder)
	if err != nil {
		return nil, err
	}
	return holder.Fail, nil
}

func mustDecodeFail(t *testing.T, doc string) *Fail {
	t.Helper()
	m, err := decodeFail(t, doc)
	if err != nil {
		t.Fatalf("decodeFail(%q): %v", doc, err)
	}
	return m
}

func TestFailIsPassive(t *testing.T) {
	m := mustDecodeFail(t, "fail: {}\n")
	if !m.Passive() {
		t.Fatal("Passive() = false, want true - fail never touches a managed remote host")
	}
}

func TestFailQueryAlwaysReportsExecute(t *testing.T) {
	m := mustDecodeFail(t, "fail: {}\n")
	req, err := m.Query(context.Background(), connection.NewAbsent(), nil)
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if req.Type != exchange.Execute {
		t.Fatalf("Type = %v, want Execute", req.Type)
	}
}

func TestFailExecuteBareReportsDefaultMessage(t *testing.T) {
	m := mustDecodeFail(t, "fail: {}\n")
	resp, err := m.Execute(context.Background(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, nil)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Type != exchange.Failed {
		t.Fatalf("Type = %v, want Failed", resp.Type)
	}
	if resp.Message != defaultFailMessage {
		t.Fatalf("Message = %q, want %q", resp.Message, defaultFailMessage)
	}
	if resp.Disposition != exchange.Drop {
		t.Fatalf("Disposition = %v, want the zero value Drop so and.errors can override it", resp.Disposition)
	}
}

func TestFailExecuteRendersCustomMsg(t *testing.T) {
	m := mustDecodeFail(t, "fail:\n  msg: 'deployment blocked: {{ .reason }}'\n")
	vars := map[string]interface{}{"reason": "maintenance"}
	resp, err := m.Execute(context.Background(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, vars)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Message != "deployment blocked: maintenance" {
		t.Fatalf("Message = %q, want %q", resp.Message, "deployment blocked: maintenance")
	}
}

func TestFailExecuteRejectsUndefinedReference(t *testing.T) {
	m := mustDecodeFail(t, "fail:\n  msg: '{{ .missing }}'\n")
	_, err := m.Execute(context.Background(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, nil)
	if err == nil {
		t.Fatal("Execute: want an error for an undefined reference")
	}
}

func TestFailExecutesInCheckModeWithoutDialing(t *testing.T) {
	m := mustDecodeFail(t, "fail: {}\n")
	req, resp, err := engine.RunTask(t.Context(), connection.NewAbsent(), m, nil, true)
	if err != nil {
		t.Fatalf("RunTask: %v", err)
	}
	if req.Type != exchange.Execute {
		t.Fatalf("request type = %v, want Execute", req.Type)
	}
	if resp.Type != exchange.Failed {
		t.Fatalf("response type = %v, want Failed - check mode still enforces fail, it never dials", resp.Type)
	}
	if resp.CheckMode {
		t.Fatal("CheckMode = true, want false - a passive module's response is never a preview (D38)")
	}
}

func TestFailUnsupportedVerdicts(t *testing.T) {
	m := mustDecodeFail(t, "fail: {}\n")
	conn := connection.NewAbsent()
	req := &exchange.TaskRequest{Type: exchange.Execute}
	if _, err := m.Create(context.Background(), conn, req, nil); err == nil {
		t.Fatal("Create: want an error, fail never creates")
	}
	if _, err := m.Modify(context.Background(), conn, req, nil); err == nil {
		t.Fatal("Modify: want an error, fail never modifies")
	}
	if _, err := m.Remove(context.Background(), conn, req, nil); err == nil {
		t.Fatal("Remove: want an error, fail never removes")
	}
}
