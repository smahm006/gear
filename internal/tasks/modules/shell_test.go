package modules

import (
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/secrets"
	"github.com/smahm006/gear/internal/templatex"
	"maps"
	"slices"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/exchange"
)

func TestShellExecute(t *testing.T) {
	t.Run("one render serves preview and execution", func(t *testing.T) {
		m := mustShell(t, "echo {{ .greeting }}")
		vars := map[string]any{"greeting": "hi"}
		action, err := m.Evaluate(templatex.NewResolver("shell", vars, secrets.NewRegistry()), nil)
		if err != nil {
			t.Fatalf("Evaluate: %v", err)
		}
		vars["greeting"] = "changed after evaluation"

		req, resp, err := engine.RunTask(t.Context(), localTestConnection(), action, false)

		if err != nil {
			t.Fatalf("RunTask: %v", err)
		}
		if req.Type != exchange.NeedsExecution || !slices.Equal(req.Changes, []string{"echo hi"}) {
			t.Errorf("request = %+v, want the rendered command to execute", req)
		}
		if resp.CommandResult.Out != "hi\n" {
			t.Errorf("Out = %q, want the command shown in the preview", resp.CommandResult.Out)
		}
	})

	t.Run("failed command keeps output", func(t *testing.T) {
		m := mustShell(t, "echo kept-on-failure; echo err-marker 1>&2; exit 42")

		_, resp, err := runModule(t, m, localTestConnection(), nil)

		if err != nil {
			t.Fatalf("runModule: %v", err)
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

		_, resp, err := runModule(t, m, localTestConnection(), nil)

		if err != nil {
			t.Fatalf("runModule: %v", err)
		}
		if resp.Type != exchange.Executed {
			t.Errorf("Type = %v, want Executed - a successful command counts as changed by default", resp.Type)
		}
		if resp.Fields == nil {
			t.Error("Fields = nil, want rc/out/err populated regardless of whether a task saves them")
		}
	})

	t.Run("configured capture leaves the shared module bounded", func(t *testing.T) {
		spy := &transportSpy{}
		conn := connection.NewTaskConnection(spy, "")
		shared := mustShell(t, "true")
		discard := connection.Capture{Mode: connection.CaptureDiscard}

		_, _, configuredErr := runModule(t, shared.WithCapture(discard), conn, nil)
		_, _, sharedErr := runModule(t, shared, conn, nil)

		if configuredErr != nil || sharedErr != nil {
			t.Fatalf("runModule: %v, %v", configuredErr, sharedErr)
		}
		if want := []connection.Capture{discard, {Mode: connection.CaptureBounded}}; !slices.Equal(spy.captures, want) {
			t.Errorf("captures passed to conn.Execute = %v, want %v", spy.captures, want)
		}
	})

	t.Run("sudo is forwarded", func(t *testing.T) {
		spy := &transportSpy{}
		conn := connection.NewTaskConnection(spy, "alice")
		m := mustShell(t, "true")
		vars := map[string]any{"gear_sudo": "ignored"}

		_, _, err := runModule(t, m, conn, vars)

		if err != nil {
			t.Fatalf("runModule: %v", err)
		}
		if !slices.Equal(spy.sudos, []string{"alice"}) {
			t.Errorf("sudo passed to conn.Execute = %v, want [alice]", spy.sudos)
		}
		if !slices.Equal(spy.captures, []connection.Capture{{Mode: connection.CaptureBounded}}) {
			t.Errorf("capture passed to conn.Execute = %v, want bounded stdout", spy.captures)
		}
		if !slices.Equal(spy.commands, []string{"true"}) {
			t.Errorf("command passed to conn.Execute = %v, want the bare unwrapped command", spy.commands)
		}
	})
}
