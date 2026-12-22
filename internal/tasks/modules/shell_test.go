package modules

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/yamlx"
)

func mustShell(t *testing.T, cmd, failedWhen, changedWhen string) *Shell {
	t.Helper()
	m, err := NewShell(cmd, failedWhen, changedWhen)
	if err != nil {
		t.Fatalf("NewShell: %v", err)
	}
	return m
}

func TestShellQueryAlwaysReportsExecute(t *testing.T) {
	m := mustShell(t, "echo {{ .greeting }}", "", "")
	req, err := m.Query(context.Background(), localTestConnection(), map[string]interface{}{"greeting": "hi"})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if req.Type != exchange.Execute {
		t.Fatalf("Type = %v, want Execute", req.Type)
	}
	if len(req.Changes) != 1 || req.Changes[0] != "echo hi" {
		t.Fatalf("Changes = %v, want the templated command alone", req.Changes)
	}
}

func TestShellCheckModeNeverRunsTheCommand(t *testing.T) {
	m := mustShell(t, "echo should-not-run", "", "")
	conn := localTestConnection()

	req, resp, err := engine.RunTask(t.Context(), conn, m, nil, true)
	if err != nil {
		t.Fatalf("RunTask: %v", err)
	}
	if req.Type != exchange.Execute {
		t.Fatalf("request type = %v, want Execute", req.Type)
	}
	if resp.Type != exchange.Skipped {
		t.Fatalf("response type = %v, want Skipped (check mode never runs the write)", resp.Type)
	}
	if len(resp.Changes) != 1 || resp.Changes[0] != "echo should-not-run" {
		t.Fatalf("Changes = %v, want the command check mode would have run", resp.Changes)
	}
}

func TestShellExitCode42Propagates(t *testing.T) {
	m := mustShell(t, "exit 42", "", "")
	resp, err := m.Execute(context.Background(), localTestConnection(), &exchange.TaskRequest{Type: exchange.Execute}, nil)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.CommandResult.RC != 42 {
		t.Fatalf("RC = %d, want 42", resp.CommandResult.RC)
	}
	if resp.Type != exchange.Failed {
		t.Fatalf("Type = %v, want Failed under the default failed_when (rc != 0)", resp.Type)
	}
}

func TestShellStdoutAndStderrAreDistinct(t *testing.T) {
	m := mustShell(t, "echo out-marker; echo err-marker 1>&2", "", "")
	resp, err := m.Execute(context.Background(), localTestConnection(), &exchange.TaskRequest{Type: exchange.Execute}, nil)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(resp.CommandResult.Out, "out-marker") || strings.Contains(resp.CommandResult.Out, "err-marker") {
		t.Errorf("Out = %q", resp.CommandResult.Out)
	}
	if !strings.Contains(resp.CommandResult.Err, "err-marker") || strings.Contains(resp.CommandResult.Err, "out-marker") {
		t.Errorf("Err = %q", resp.CommandResult.Err)
	}
}

func TestShellOutputRetainedOnFailure(t *testing.T) {
	m := mustShell(t, "echo kept-on-failure; exit 1", "", "")
	resp, err := m.Execute(context.Background(), localTestConnection(), &exchange.TaskRequest{Type: exchange.Execute}, nil)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Type != exchange.Failed {
		t.Fatalf("Type = %v, want Failed", resp.Type)
	}
	if !strings.Contains(resp.CommandResult.Out, "kept-on-failure") {
		t.Errorf("Out = %q, want the output a failed command still produced", resp.CommandResult.Out)
	}
}

func TestShellFailedWhenEvaluatedAgainstRealValues(t *testing.T) {
	cases := []struct {
		name       string
		cmd        string
		failedWhen string
		wantType   exchange.Response
	}{
		{name: "default fails on non-zero rc", cmd: "exit 7", failedWhen: "", wantType: exchange.Failed},
		{name: "default matches on rc==0", cmd: "exit 0", failedWhen: "", wantType: exchange.Executed},
		{name: "custom failed_when overrides the default", cmd: "exit 7", failedWhen: "false", wantType: exchange.Executed},
		{name: "custom failed_when inspects out", cmd: `echo nope`, failedWhen: `contains .out "nope"`, wantType: exchange.Failed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := mustShell(t, tc.cmd, tc.failedWhen, "")
			resp, err := m.Execute(context.Background(), localTestConnection(), &exchange.TaskRequest{Type: exchange.Execute}, nil)
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if resp.Type != tc.wantType {
				t.Fatalf("Type = %v, want %v (rc=%d out=%q)", resp.Type, tc.wantType, resp.CommandResult.RC, resp.CommandResult.Out)
			}
		})
	}
}

func TestShellChangedWhenFalseSuppressesChanged(t *testing.T) {
	m := mustShell(t, "true", "", "false")
	resp, err := m.Execute(context.Background(), localTestConnection(), &exchange.TaskRequest{Type: exchange.Execute}, nil)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Type != exchange.Validated {
		t.Fatalf("Type = %v, want Validated - changed_when: \"false\" must suppress the changed count", resp.Type)
	}
}

func TestShellChangedWhenDefaultsToChanged(t *testing.T) {
	m := mustShell(t, "true", "", "")
	resp, err := m.Execute(context.Background(), localTestConnection(), &exchange.TaskRequest{Type: exchange.Execute}, nil)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Type != exchange.Executed {
		t.Fatalf("Type = %v, want Executed - a successful command counts as changed by default", resp.Type)
	}
}

func TestShellFieldsPopulatesRcOutAndErr(t *testing.T) {
	m := mustShell(t, "echo saved-output 1>&2", "", "")
	resp, err := m.Execute(context.Background(), localTestConnection(), &exchange.TaskRequest{Type: exchange.Execute}, nil)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Fields["rc"] != 0 {
		t.Errorf("Fields[rc] = %v, want 0", resp.Fields["rc"])
	}
	if !strings.Contains(resp.Fields["err"].(string), "saved-output") {
		t.Errorf("Fields[err] = %q, want it to contain the command's stderr", resp.Fields["err"])
	}
	if resp.Fields["out"] != "" {
		t.Errorf("Fields[out] = %q, want empty - nothing was written to stdout", resp.Fields["out"])
	}
}

func TestShellFieldsPopulatedEvenWithoutSave(t *testing.T) {
	// save is a task-level keyword (D1), not shell's own - shell always
	// reports its own fields and leaves whether anything is bound under a
	// name to the task envelope.
	m := mustShell(t, "true", "", "")
	resp, err := m.Execute(context.Background(), localTestConnection(), &exchange.TaskRequest{Type: exchange.Execute}, nil)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Fields == nil {
		t.Fatal("Fields = nil, want rc/out/err populated regardless of whether a task saves them")
	}
}

func TestShellOutputTruncatedAtCap(t *testing.T) {
	m := mustShell(t, "yes a | head -c "+strconv.Itoa(64*1024+1), "", "")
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

	m := mustShell(t, "echo $GREETING", "", "")
	resp, err := m.Execute(context.Background(), conn, &exchange.TaskRequest{Type: exchange.Execute}, nil)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if strings.TrimSpace(resp.CommandResult.Out) != "hi; touch /tmp/should-not-exist" {
		t.Errorf("Out = %q, want the literal hostile value, not an interpreted command", resp.CommandResult.Out)
	}
}

func TestShellCmdIsTemplated(t *testing.T) {
	m := mustShell(t, "echo {{ .name }}", "", "")
	resp, err := m.Execute(context.Background(), localTestConnection(), &exchange.TaskRequest{Type: exchange.Execute}, map[string]interface{}{"name": "templated-value"})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if strings.TrimSpace(resp.CommandResult.Out) != "templated-value" {
		t.Fatalf("Out = %q, want cmd rendered against vars", resp.CommandResult.Out)
	}
}

func TestShellCreateModifyRemoveAreUnsupported(t *testing.T) {
	m := mustShell(t, "true", "", "")
	conn := localTestConnection()
	req := &exchange.TaskRequest{Type: exchange.Execute}

	for name, call := range map[string]func() (*exchange.TaskResponse, error){
		"Create": func() (*exchange.TaskResponse, error) { return m.Create(context.Background(), conn, req, nil) },
		"Modify": func() (*exchange.TaskResponse, error) { return m.Modify(context.Background(), conn, req, nil) },
		"Remove": func() (*exchange.TaskResponse, error) { return m.Remove(context.Background(), conn, req, nil) },
	} {
		_, err := call()
		var unsupported *UnsupportedVerdictError
		if !errors.As(err, &unsupported) {
			t.Errorf("%s: err = %v, want *UnsupportedVerdictError", name, err)
		}
	}
}

func TestShellMalformedFailedWhenErrorsAtConstruction(t *testing.T) {
	if _, err := NewShell("true", "if .rc", ""); err == nil {
		t.Fatal("NewShell with a disallowed construct in failed_when: want an error, got nil")
	}
}

func TestShellMalformedChangedWhenErrorsAtConstruction(t *testing.T) {
	if _, err := NewShell("true", "", "range .rc"); err == nil {
		t.Fatal("NewShell with a disallowed construct in changed_when: want an error, got nil")
	}
}

func TestShellUnmarshalYAMLRejectsSaveAsAModuleField(t *testing.T) {
	// save moved to the task envelope (D1) - shell itself must not accept
	// it as one of its own fields.
	var shell Shell
	err := yamlx.Unmarshal("", []byte("cmd: echo hi\nsave: foo\n"), &shell)
	if err == nil {
		t.Fatal("Unmarshal with save: want a strict-decode error, got nil")
	}
}

func TestShellUnmarshalYAMLAppliesDefaultsAndValidatesConditions(t *testing.T) {
	var shell Shell
	doc := "cmd: echo hi\n"
	if err := yamlx.Unmarshal("", []byte(doc), &shell); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if shell.Cmd != "echo hi" {
		t.Fatalf("Cmd = %q, want echo hi", shell.Cmd)
	}

	resp, err := shell.Execute(context.Background(), localTestConnection(), &exchange.TaskRequest{Type: exchange.Execute}, nil)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Type != exchange.Executed {
		t.Fatalf("Type = %v, want Executed under the default conditions", resp.Type)
	}
}

type transportSpy struct {
	connection.Transport
	result   exchange.CommandResult
	commands []string
	sudos    []string
}

func (c *transportSpy) Execute(ctx context.Context, command, sudo string) *exchange.TaskResponse {
	c.commands = append(c.commands, command)
	c.sudos = append(c.sudos, sudo)
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Executed
	resp.CommandResult = &c.result
	return resp
}

func TestShellSudoReachesConnectionUnwrapped(t *testing.T) {
	tests := []struct {
		name string
		sudo string
	}{
		{name: "no sudo in effect", sudo: ""},
		{name: "cli-level sudo", sudo: "alice"},
		{name: "play-level sudo overriding cli", sudo: "bob"},
		{name: "task-level sudo overriding play and cli", sudo: "carol"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			spy := &transportSpy{}
			conn := connection.NewTaskConnection(spy, tc.sudo)
			m := mustShell(t, "true", "", "")
			vars := map[string]any{"gear_sudo": "ignored"}

			if _, err := m.Execute(context.Background(), conn, &exchange.TaskRequest{Type: exchange.Execute}, vars); err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if len(spy.sudos) != 1 || spy.sudos[0] != tc.sudo {
				t.Fatalf("sudo passed to conn.Execute = %v, want [%q]", spy.sudos, tc.sudo)
			}
			if len(spy.commands) != 1 || spy.commands[0] != "true" {
				t.Fatalf("command passed to conn.Execute = %v, want [\"true\"] (bare, unwrapped)", spy.commands)
			}
		})
	}
}

func TestShellUnmarshalYAMLRejectsMalformedCondition(t *testing.T) {
	var shell Shell
	doc := "cmd: echo hi\nfailed_when: \"if .rc\"\n"
	err := yamlx.Unmarshal("", []byte(doc), &shell)
	if err == nil {
		t.Fatal("Unmarshal with a disallowed construct in failed_when: want an error, got nil")
	}
	if !strings.Contains(err.Error(), "if is not allowed in a condition") {
		t.Fatalf("err = %v, want it to surface the condition whitelist's own message", err)
	}
}

func localTestConnection() connection.Connection {
	return connection.NewTaskConnection(connection.NewLocal(inventory.NewHost("localhost")), "")
}
