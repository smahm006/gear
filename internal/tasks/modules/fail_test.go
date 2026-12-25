package modules

import (
	"context"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/exchange"
)

func TestFailExecute(t *testing.T) {
	t.Run("default message", func(t *testing.T) {
		m := mustDecodeFail(t, "fail: {}\n")

		resp, err := m.Execute(t.Context(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, nil)

		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if resp.Type != exchange.Failed {
			t.Errorf("Type = %v, want Failed", resp.Type)
		}
		if resp.Message != defaultFailMessage {
			t.Errorf("Message = %q, want %q", resp.Message, defaultFailMessage)
		}
		if resp.Disposition != exchange.Drop {
			t.Errorf("Disposition = %v, want the zero value Drop so and.errors can override it", resp.Disposition)
		}
	})

	t.Run("rendered message", func(t *testing.T) {
		m := mustDecodeFail(t, "fail:\n  msg: 'deployment blocked: {{ .reason }}'\n")
		vars := map[string]interface{}{"reason": "maintenance"}

		resp, err := m.Execute(t.Context(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, vars)

		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if resp.Message != "deployment blocked: maintenance" {
			t.Errorf("Message = %q, want %q", resp.Message, "deployment blocked: maintenance")
		}
	})

	t.Run("undefined variable", func(t *testing.T) {
		m := mustDecodeFail(t, "fail:\n  msg: '{{ .missing }}'\n")

		_, err := m.Execute(t.Context(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, nil)

		if err == nil {
			t.Fatal("Execute: want an error for an undefined reference")
		}
	})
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
		t.Fatal("CheckMode = true, want false - a passive module's response is never a preview")
	}
}
