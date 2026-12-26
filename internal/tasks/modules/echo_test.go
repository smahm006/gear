package modules

import (
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/exchange"
)

func TestEchoDecoding(t *testing.T) {
	t.Run("missing message", func(t *testing.T) {
		want := (&MissingMsgError{}).Error()

		_, err := decodeEcho(t, "echo: {}\n")

		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("decodeEcho(echo: {}) = %v, want it to contain %q", err, want)
		}
	})
}

func TestEchoExecute(t *testing.T) {
	t.Run("rendered message", func(t *testing.T) {
		m := mustDecodeEcho(t, "echo:\n  msg: 'hello {{ .name }}'\n")
		vars := map[string]interface{}{"name": "world"}

		resp, err := m.Execute(t.Context(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.NeedsExecution}, vars)

		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if resp.Type != exchange.Validated {
			t.Errorf("Type = %v, want Validated", resp.Type)
		}
		if resp.Message != "hello world" {
			t.Errorf("Message = %q, want %q", resp.Message, "hello world")
		}
	})

	t.Run("undefined variable", func(t *testing.T) {
		m := mustDecodeEcho(t, "echo:\n  msg: '{{ .missing }}'\n")

		_, err := m.Execute(t.Context(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.NeedsExecution}, nil)

		if err == nil {
			t.Fatal("Execute: want an error for an undefined reference")
		}
	})
}
