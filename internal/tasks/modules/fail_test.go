package modules

import (
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/exchange"
)

func TestFailExecute(t *testing.T) {
	t.Run("default message", func(t *testing.T) {
		m := mustDecodeFail(t, "fail: {}\n")

		_, resp, err := runModule(t, m, connection.NewAbsent(), nil)

		if err != nil {
			t.Fatalf("runModule: %v", err)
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

		_, resp, err := runModule(t, m, connection.NewAbsent(), vars)

		if err != nil {
			t.Fatalf("runModule: %v", err)
		}
		if resp.Message != "deployment blocked: maintenance" {
			t.Errorf("Message = %q, want %q", resp.Message, "deployment blocked: maintenance")
		}
	})

	t.Run("undefined variable", func(t *testing.T) {
		m := mustDecodeFail(t, "fail:\n  msg: '{{ .missing }}'\n")

		_, _, err := runModule(t, m, connection.NewAbsent(), nil)

		if err == nil {
			t.Fatal("runModule: want an error for an undefined reference")
		}
	})
}
