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
		ctx := context.Background()

		first := conn.Execute(ctx, "echo out-marker; echo err-marker 1>&2; exit 42", "")
		second := conn.Execute(ctx, "echo $GREETING", "")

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

		resp := conn.Execute(context.Background(), "yes a | head -c "+strconv.Itoa(captureLimit+1), "")

		out := resp.CommandResult.Out
		if !strings.Contains(out, "truncated 1 bytes") {
			t.Errorf("Out does not report the truncated byte count, last 40 chars: %q", out[len(out)-40:])
		}
	})

	t.Run("cancels", func(t *testing.T) {
		conn := NewLocal(inventory.NewHost("localhost"))
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()

		start := time.Now()
		resp := conn.Execute(ctx, "sleep 5", "")
		elapsed := time.Since(start)

		if elapsed > 3*time.Second {
			t.Fatalf("Execute took %v, want it to abandon the command near the context deadline plus its kill grace period", elapsed)
		}
		if resp.Type != exchange.Failed {
			t.Errorf("response.Type = %v, want Failed once the context is cancelled", resp.Type)
		}
	})
}

func TestLocalWhoAmI(t *testing.T) {
	t.Run("current user", func(t *testing.T) {
		conn := NewLocal(inventory.NewHost("localhost"))

		who, err := conn.WhoAmI(context.Background())

		if err != nil {
			t.Fatalf("WhoAmI() error = %v", err)
		}
		if who == "" {
			t.Error("WhoAmI() = \"\", want a username")
		}
	})
}
