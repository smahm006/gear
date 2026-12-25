package modules

import (
	"context"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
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

		resp, err := m.Execute(t.Context(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, vars)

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

		_, err := m.Execute(t.Context(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, nil)

		if err == nil {
			t.Fatal("Execute: want an error for an undefined reference")
		}
	})
}

func TestEchoIsPassive(t *testing.T) {
	m := mustDecodeEcho(t, "echo:\n  msg: hi\n")
	if !engine.Passive(m) {
		t.Fatal("engine did not recognize passive module")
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
