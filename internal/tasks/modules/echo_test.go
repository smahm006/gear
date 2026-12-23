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

func decodeEcho(t *testing.T, doc string) (*Echo, error) {
	t.Helper()
	var holder struct {
		Echo *Echo `yaml:"echo"`
	}
	err := yamlx.Unmarshal("", []byte(doc), &holder)
	if err != nil {
		return nil, err
	}
	return holder.Echo, nil
}

func mustDecodeEcho(t *testing.T, doc string) *Echo {
	t.Helper()
	m, err := decodeEcho(t, doc)
	if err != nil {
		t.Fatalf("decodeEcho(%q): %v", doc, err)
	}
	return m
}

func TestEchoRejectsMissingMsg(t *testing.T) {
	_, err := decodeEcho(t, "echo: {}\n")
	want := (&MissingMsgError{}).Error()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Unmarshal(echo: {}) = %v, want it to contain %q", err, want)
	}
}

func TestEchoIsPassiveAndPresents(t *testing.T) {
	m := mustDecodeEcho(t, "echo:\n  msg: hi\n")
	if !m.Passive() {
		t.Fatal("Passive() = false, want true - echo never touches a managed remote host")
	}
	if m.Presents() != "echo" {
		t.Fatalf("Presents() = %q, want \"echo\"", m.Presents())
	}
}

func TestEchoQueryAlwaysReportsExecute(t *testing.T) {
	m := mustDecodeEcho(t, "echo:\n  msg: hi\n")
	req, err := m.Query(context.Background(), connection.NewAbsent(), nil)
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if req.Type != exchange.Execute {
		t.Fatalf("Type = %v, want Execute", req.Type)
	}
}

func TestEchoExecuteRendersMsgAndReportsUnchanged(t *testing.T) {
	m := mustDecodeEcho(t, "echo:\n  msg: 'hello {{ .name }}'\n")
	vars := map[string]interface{}{"name": "world"}
	resp, err := m.Execute(context.Background(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, vars)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Type != exchange.Validated {
		t.Fatalf("Type = %v, want Validated (unchanged by default)", resp.Type)
	}
	if resp.Message != "hello world" {
		t.Fatalf("Message = %q, want %q", resp.Message, "hello world")
	}
}

func TestEchoExecuteRejectsUndefinedReference(t *testing.T) {
	m := mustDecodeEcho(t, "echo:\n  msg: '{{ .missing }}'\n")
	_, err := m.Execute(context.Background(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, nil)
	if err == nil {
		t.Fatal("Execute: want an error for an undefined reference")
	}
}

func TestEchoExecutesInCheckModeWithoutDialing(t *testing.T) {
	m := mustDecodeEcho(t, "echo:\n  msg: hi\n")
	req, resp, err := engine.RunTask(t.Context(), connection.NewAbsent(), m, nil, true)
	if err != nil {
		t.Fatalf("RunTask: %v", err)
	}
	if req.Type != exchange.Execute {
		t.Fatalf("request type = %v, want Execute", req.Type)
	}
	if resp.Type != exchange.Validated {
		t.Fatalf("response type = %v, want Validated - check mode still echoes, it never dials", resp.Type)
	}
	if resp.Message != "hi" {
		t.Fatalf("Message = %q, want %q", resp.Message, "hi")
	}
}

func TestEchoUnsupportedVerdicts(t *testing.T) {
	m := mustDecodeEcho(t, "echo:\n  msg: hi\n")
	conn := connection.NewAbsent()
	req := &exchange.TaskRequest{Type: exchange.Execute}
	if _, err := m.Create(context.Background(), conn, req, nil); err == nil {
		t.Fatal("Create: want an error, echo never creates")
	}
	if _, err := m.Modify(context.Background(), conn, req, nil); err == nil {
		t.Fatal("Modify: want an error, echo never modifies")
	}
	if _, err := m.Remove(context.Background(), conn, req, nil); err == nil {
		t.Fatal("Remove: want an error, echo never removes")
	}
}
