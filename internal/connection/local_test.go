package connection

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/inventory"
)

func TestLocalExecute(t *testing.T) {
	t.Run("reuses the connection and preserves results", func(t *testing.T) {
		marker := filepath.Join(t.TempDir(), "injected")
		greeting := "hi; touch " + marker
		host := inventory.NewHost("localhost")
		host.Environment["GREETING"] = greeting
		conn := NewLocal(host)
		ctx := t.Context()

		first := conn.Execute(ctx, "echo out-marker; echo err-marker 1>&2; exit 42", "", Capture{})
		second := conn.Execute(ctx, "echo $GREETING", "", Capture{})

		if got := first.CommandResult; got.RC != 42 || got.Out != "out-marker\n" || got.Err != "err-marker\n" {
			t.Errorf("first command: rc=%d out=%q err=%q, want rc 42 with each stream kept apart", got.RC, got.Out, got.Err)
		}
		if got := second.CommandResult; got.RC != 0 || got.Out != greeting+"\n" || got.Err != "" {
			t.Errorf("second command: rc=%d out=%q err=%q, want rc 0 and the literal value %q", got.RC, got.Out, got.Err, greeting)
		}
		if _, err := os.Stat(marker); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Stat(%s) = %v, want the environment value left uninterpreted", marker, err)
		}
	})

	t.Run("truncates at the cap", func(t *testing.T) {
		conn := NewLocal(inventory.NewHost("localhost"))

		resp := conn.Execute(t.Context(), "yes a | head -c "+strconv.Itoa(DefaultCaptureLimit+1), "", Capture{})

		got := resp.CommandResult
		if len(got.Out) != DefaultCaptureLimit || got.OutDiscarded != 1 || strings.Trim(got.Out, "a\n") != "" {
			t.Errorf("Out = %d bytes, %d discarded, want %d clean bytes and 1 discarded", len(got.Out), got.OutDiscarded, DefaultCaptureLimit)
		}
	})

	t.Run("cancels", func(t *testing.T) {
		conn := NewLocal(inventory.NewHost("localhost"))
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()

		start := time.Now()
		resp := conn.Execute(ctx, "echo early; echo warn >&2; exec sleep 5", "", Capture{})
		elapsed := time.Since(start)

		if elapsed > 3*time.Second {
			t.Fatalf("Execute took %v, want it to abandon the command near the context deadline plus its kill grace period", elapsed)
		}
		if resp.Type != exchange.Failed {
			t.Errorf("response.Type = %v, want Failed once the context is cancelled", resp.Type)
		}
		if got := resp.CommandResult; got.RC != noExitStatus || got.Out != "early\n" || got.Err != "warn\n" {
			t.Errorf("rc=%d out=%q err=%q, want no status and only what the command wrote", got.RC, got.Out, got.Err)
		}
		if !errors.Is(resp.Error, context.DeadlineExceeded) {
			t.Errorf("Error = %v, want DeadlineExceeded", resp.Error)
		}
	})
}

func TestLocalWhoAmI(t *testing.T) {
	t.Run("current user", func(t *testing.T) {
		conn := NewLocal(inventory.NewHost("localhost"))

		who, err := conn.WhoAmI(t.Context())

		if err != nil {
			t.Fatalf("WhoAmI() error = %v", err)
		}
		if who == "" {
			t.Error("WhoAmI() = \"\", want a username")
		}
	})
}
