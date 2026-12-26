package modules

import (
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/exchange"
)

func TestFailExecute(t *testing.T) {
	t.Run("default message", func(t *testing.T) {
		m := mustDecodeFail(t, "fail: {}\n")

		resp, err := m.Execute(t.Context(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.NeedsExecution}, nil)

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

		resp, err := m.Execute(t.Context(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.NeedsExecution}, vars)

		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if resp.Message != "deployment blocked: maintenance" {
			t.Errorf("Message = %q, want %q", resp.Message, "deployment blocked: maintenance")
		}
	})

	t.Run("undefined variable", func(t *testing.T) {
		m := mustDecodeFail(t, "fail:\n  msg: '{{ .missing }}'\n")

		_, err := m.Execute(t.Context(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.NeedsExecution}, nil)

		if err == nil {
			t.Fatal("Execute: want an error for an undefined reference")
		}
	})
}
