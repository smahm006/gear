package modules

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/yamlx"
)

func TestShellExecute(t *testing.T) {
	t.Run("query renders the command", func(t *testing.T) {
		m := mustShell(t, "echo {{ .greeting }}")
		vars := map[string]interface{}{"greeting": "hi"}

		req, err := m.Query(t.Context(), localTestConnection(), vars)

		if err != nil {
			t.Fatalf("Query: %v", err)
		}
		if req.Type != exchange.Execute {
			t.Errorf("Type = %v, want Execute", req.Type)
		}
		if len(req.Changes) != 1 || req.Changes[0] != "echo hi" {
			t.Errorf("Changes = %v, want the templated command alone", req.Changes)
		}
	})

	t.Run("failed command keeps output", func(t *testing.T) {
		m := mustShell(t, "echo kept-on-failure; echo err-marker 1>&2; exit 42")

		resp, err := m.Execute(t.Context(), localTestConnection(), &exchange.TaskRequest{Type: exchange.Execute}, nil)

		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if resp.Type != exchange.Failed {
			t.Errorf("Type = %v, want Failed", resp.Type)
		}
		want := exchange.CommandResult{RC: 42, Out: "kept-on-failure\n", Err: "err-marker\n"}
		if got := *resp.CommandResult; got.RC != want.RC || got.Out != want.Out || got.Err != want.Err {
			t.Errorf("CommandResult = %+v, want %+v", got, want)
		}
		fields := map[string]interface{}{"rc": want.RC, "out": want.Out, "err": want.Err}
		if !maps.Equal(resp.Fields, fields) {
			t.Errorf("Fields = %#v, want %#v", resp.Fields, fields)
		}
	})

	t.Run("success is a change", func(t *testing.T) {
		m := mustShell(t, "true")

		resp, err := m.Execute(t.Context(), localTestConnection(), &exchange.TaskRequest{Type: exchange.Execute}, nil)

		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if resp.Type != exchange.Executed {
			t.Errorf("Type = %v, want Executed - a successful command counts as changed by default", resp.Type)
		}
		if resp.Fields == nil {
			t.Error("Fields = nil, want rc/out/err populated regardless of whether a task saves them")
		}
	})

	t.Run("command is rendered", func(t *testing.T) {
		m := mustShell(t, "echo {{ .name }}")
		vars := map[string]interface{}{"name": "templated-value"}

		resp, err := m.Execute(t.Context(), localTestConnection(), &exchange.TaskRequest{Type: exchange.Execute}, vars)

		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if strings.TrimSpace(resp.CommandResult.Out) != "templated-value" {
			t.Errorf("Out = %q, want cmd rendered against vars", resp.CommandResult.Out)
		}
	})

	t.Run("sudo is forwarded", func(t *testing.T) {
		spy := &transportSpy{}
		conn := connection.NewTaskConnection(spy, "alice")
		m := mustShell(t, "true")
		vars := map[string]any{"gear_sudo": "ignored"}

		_, err := m.Execute(t.Context(), conn, &exchange.TaskRequest{Type: exchange.Execute}, vars)

		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if !slices.Equal(spy.sudos, []string{"alice"}) {
			t.Errorf("sudo passed to conn.Execute = %v, want [alice]", spy.sudos)
		}
		if !slices.Equal(spy.commands, []string{"true"}) {
			t.Errorf("command passed to conn.Execute = %v, want the bare unwrapped command", spy.commands)
		}
	})
}

func TestShellOutputTruncatedAtCap(t *testing.T) {
	m := mustShell(t, "yes a | head -c "+strconv.Itoa(64*1024+1))
	resp, err := m.Execute(context.Background(), localTestConnection(), &exchange.TaskRequest{Type: exchange.Execute}, nil)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(resp.CommandResult.Out, "truncated 1 bytes") {
		out := resp.CommandResult.Out
		tail := out
		if len(tail) > 40 {
			tail = tail[len(tail)-40:]
		}
		t.Errorf("Out does not report the truncated byte count, last 40 chars: %q", tail)
	}
}

func TestShellHostileEnvironmentIsQuoted(t *testing.T) {
	host := inventory.NewHost("localhost")
	host.Environment["GREETING"] = "hi; touch /tmp/should-not-exist"
	conn := connection.NewTaskConnection(connection.NewLocal(host), "")

	m := mustShell(t, "echo $GREETING")
	resp, err := m.Execute(context.Background(), conn, &exchange.TaskRequest{Type: exchange.Execute}, nil)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if strings.TrimSpace(resp.CommandResult.Out) != "hi; touch /tmp/should-not-exist" {
		t.Errorf("Out = %q, want the literal hostile value, not an interpreted command", resp.CommandResult.Out)
	}
}

func TestShellUnmarshalYAMLRejectsSaveAsAModuleField(t *testing.T) {
	var shell Shell
	err := yamlx.Unmarshal("", []byte("cmd: echo hi\nsave: foo\n"), &shell)
	if err == nil {
		t.Fatal("Unmarshal with save: want a strict-decode error, got nil")
	}
}

func TestShellUnmarshalYAMLRejectsReportAsAModuleField(t *testing.T) {
	var shell Shell
	err := yamlx.Unmarshal("", []byte("cmd: echo hi\nreport:\n  changed: false\n"), &shell)
	if err == nil {
		t.Fatal("Unmarshal with report: want a strict-decode error, got nil")
	}
}
