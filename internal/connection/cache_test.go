package connection

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/inventory"
	"golang.org/x/crypto/ssh"
)

func TestCacheFor(t *testing.T) {
	t.Run("local reuse", func(t *testing.T) {
		cache := NewCache(&cli.Config{})
		host := inventory.NewHost("localhost")

		first := cache.For(host).conn
		second := cache.For(host).conn

		if _, ok := first.(*Local); !ok {
			t.Fatalf("For(localhost) = %T, want *Local", first)
		}
		if first != second {
			t.Error("For() returned a different connection for the same host - the cache must reuse it, not rebuild it")
		}
	})

	t.Run("concurrent SSH lookups", func(t *testing.T) {
		cache := NewCache(&cli.Config{})
		var wg sync.WaitGroup

		for i := range 32 {
			wg.Go(func() {
				cache.For(inventory.NewHost(fmt.Sprintf("host-%d", i%4)))
			})
		}
		wg.Wait()

		if len(cache.targets) != 4 {
			t.Fatalf("cache has %d targets, want 4 distinct hosts", len(cache.targets))
		}
		for name, target := range cache.targets {
			if _, ok := target.conn.(*SSH); !ok {
				t.Errorf("For(%s) = %T, want *SSH", name, target.conn)
			}
		}
	})
}

func TestTargetConnect(t *testing.T) {
	t.Run("concurrent callers share one dial", func(t *testing.T) {
		spy := &connectionSpy{}
		target := &Target{conn: spy}
		var wg sync.WaitGroup

		for range 16 {
			wg.Go(func() {
				if _, err := target.Connect(t.Context(), ""); err != nil {
					t.Errorf("Connect: %v", err)
				}
			})
		}
		wg.Wait()

		if spy.connectCalls != 1 {
			t.Errorf("Connect called %d times, want 1", spy.connectCalls)
		}
	})
}

func TestTargetAdmit(t *testing.T) {
	t.Run("serialises overlapping work", func(t *testing.T) {
		// The virtual clock advances only when every contender is blocked, so
		// the holder sleeps while the others are waiting on it.
		synctest.Test(t, func(t *testing.T) {
			target := &Target{}
			// A lost release expires the waiting callers instead of hanging.
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			var mu sync.Mutex
			inside := 0
			maxInside := 0
			var wg sync.WaitGroup

			for range 8 {
				wg.Go(func() {
					release, err := target.Admit(ctx)
					if err != nil {
						t.Errorf("Admit: %v", err)
						return
					}
					mu.Lock()
					inside++
					maxInside = max(maxInside, inside)
					mu.Unlock()
					time.Sleep(time.Millisecond)
					mu.Lock()
					inside--
					mu.Unlock()
					release()
				})
			}
			wg.Wait()

			if maxInside != 1 {
				t.Fatalf("max concurrent admissions = %d, want 1 - a target must serialize overlapping work", maxInside)
			}
		})
	})

	t.Run("cancels while waiting", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			target := &Target{}
			holder, err := target.Admit(t.Context())
			if err != nil {
				t.Fatalf("Admit: %v", err)
			}
			defer holder()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				release, err := target.Admit(ctx)
				if err == nil {
					release()
				}
				done <- err
			}()
			// Returns once the second caller is blocked inside Admit.
			synctest.Wait()

			cancel()

			select {
			case err := <-done:
				if err != context.Canceled {
					t.Fatalf("Admit = %v, want context.Canceled", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("Admit did not return after ctx cancellation")
			}
		})
	})
}

func TestTargetWithdrawal(t *testing.T) {
	t.Run("lost client", func(t *testing.T) {
		host, cfg := newTestSSHHost(t, startTestSSHServer(t, testSSHPassword))
		cache := NewCache(cfg)
		t.Cleanup(func() { cache.Close(context.Background()) })
		target := cache.For(host)
		release, err := target.Admit(t.Context())
		if err != nil {
			t.Fatalf("Admit: %v", err)
		}
		conn, err := target.Connect(t.Context(), "")
		if err != nil {
			t.Fatalf("Connect: %v", err)
		}
		client := target.conn.(*SSH).Client
		// A later task for the same target waits its turn while this one runs.
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		queued := make(chan error, 1)
		go func() {
			release, err := target.Admit(ctx)
			if err != nil {
				queued <- err
				return
			}
			defer release()
			_, err = target.Connect(ctx, "")
			queued <- err
		}()
		marker := filepath.Join(t.TempDir(), "submissions")
		running := make(chan *exchange.TaskResponse, 1)
		go func() {
			running <- conn.Execute(ctx, "echo run >> "+marker+"; sleep 1", Capture{})
		}()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
			if data, _ := os.ReadFile(marker); len(data) > 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("command never started")
			}
		}

		client.Close()
		first := <-running
		release()
		queuedErr := <-queued
		later := conn.Execute(t.Context(), "echo run >> "+marker, Capture{})

		var lost *LostError
		if !errors.As(first.Error, &lost) || lost.Host != host.Name {
			t.Fatalf("interrupted command error = %v, want *LostError for %s", first.Error, host.Name)
		}
		for name, err := range map[string]error{"queued waiter": queuedErr, "later command": later.Error} {
			var withdrawn *WithdrawnError
			if !errors.As(err, &withdrawn) || withdrawn.Host != host.Name || withdrawn.Cause != error(lost) {
				t.Errorf("%s error = %v, want *WithdrawnError carrying the first cause", name, err)
			}
		}
		if cache.For(host) != target {
			t.Error("For() replaced the withdrawn target")
		}
		if target.conn.(*SSH).Client != client {
			t.Error("withdrawn target dialled again")
		}
		data, err := os.ReadFile(marker)
		if err != nil || string(data) != "run\n" {
			t.Errorf("submissions = %q, %v, want exactly one", data, err)
		}
	})

	t.Run("dead idle client", func(t *testing.T) {
		host, cfg := newTestSSHHost(t, startTestSSHServer(t, testSSHPassword))
		cache := NewCache(cfg)
		t.Cleanup(func() { cache.Close(context.Background()) })
		target := cache.For(host)
		conn, err := target.Connect(t.Context(), "")
		if err != nil {
			t.Fatalf("Connect: %v", err)
		}
		client := target.conn.(*SSH).Client
		client.Close()
		// Returns once the client has finished tearing down, as an idle
		// client has long before its next use.
		client.Wait()
		marker := filepath.Join(t.TempDir(), "submissions")

		resp := conn.Execute(t.Context(), "touch "+marker, Capture{})

		var lost *LostError
		if !errors.As(resp.Error, &lost) || !errors.Is(resp.Error, io.EOF) {
			t.Errorf("Error = %v, want *LostError wrapping io.EOF", resp.Error)
		}
		if target.Err() == nil {
			t.Error("target stayed eligible after its client died")
		}
		if _, err := os.Stat(marker); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Stat(marker) = %v, want the command never submitted", err)
		}
		// A new invocation starts from an empty cache.
		fresh := NewCache(cfg)
		t.Cleanup(func() { fresh.Close(context.Background()) })
		if _, err := fresh.For(host).Connect(t.Context(), ""); err != nil {
			t.Errorf("Connect in a new cache = %v, want success", err)
		}
	})

	t.Run("failed establishment", func(t *testing.T) {
		host, cfg := newTestSSHHost(t, startTestSSHServer(t, testSSHPassword))
		host.Variables["gear_ssh_password"] = "wrong"
		cache := NewCache(cfg)
		t.Cleanup(func() { cache.Close(context.Background()) })
		target := cache.For(host)

		_, first := target.Connect(t.Context(), "")
		host.Variables["gear_ssh_password"] = testSSHPassword
		_, second := target.Connect(t.Context(), "")

		if first == nil {
			t.Fatal("Connect with a wrong password succeeded")
		}
		var withdrawn *WithdrawnError
		if !errors.As(second, &withdrawn) || withdrawn.Cause != first {
			t.Errorf("second Connect = %v, want *WithdrawnError carrying %v", second, first)
		}
	})

	t.Run("cancelled establishment", func(t *testing.T) {
		host, cfg := newTestSSHHost(t, startTestSSHServer(t, testSSHPassword))
		cache := NewCache(cfg)
		t.Cleanup(func() { cache.Close(context.Background()) })
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		_, cancelled := cache.For(host).Connect(ctx, "")
		_, err := cache.For(host).Connect(t.Context(), "")

		if cancelled == nil || err != nil {
			t.Errorf("Connect = %v then %v, want only the cancelled attempt to fail", cancelled, err)
		}
	})

	t.Run("healthy client", func(t *testing.T) {
		host, cfg := newTestSSHHost(t, startTestSSHServer(t, testSSHPassword))
		cache := NewCache(cfg)
		t.Cleanup(func() { cache.Close(context.Background()) })
		conn, err := cache.For(host).Connect(t.Context(), "")
		if err != nil {
			t.Fatalf("Connect: %v", err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()

		exited := conn.Execute(t.Context(), "exit 42", Capture{})
		cancelled := conn.Execute(ctx, "exec sleep 5", Capture{})

		if exited.Error != nil || exited.CommandResult == nil || exited.CommandResult.RC != 42 {
			t.Errorf("exit 42 = %+v, want a nonzero status on a healthy connection", exited)
		}
		if !errors.Is(cancelled.Error, context.DeadlineExceeded) {
			t.Errorf("cancelled command error = %v, want the caller's deadline", cancelled.Error)
		}
		if err := cache.For(host).Err(); err != nil {
			t.Errorf("Err() = %v after a nonzero exit and a cancellation, want nil", err)
		}
	})

	t.Run("refused channel", func(t *testing.T) {
		config := &ssh.ServerConfig{NoClientAuth: true}
		config.AddHostKey(newTestEd25519Signer(t))
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listening: %v", err)
		}
		t.Cleanup(func() { listener.Close() })
		go func() {
			peer, err := listener.Accept()
			if err != nil {
				return
			}
			_, channels, requests, err := ssh.NewServerConn(peer, config)
			if err != nil {
				return
			}
			go ssh.DiscardRequests(requests)
			for channel := range channels {
				channel.Reject(ssh.ResourceShortage, "no more sessions")
			}
		}()
		hostname, port, err := net.SplitHostPort(listener.Addr().String())
		if err != nil {
			t.Fatalf("SplitHostPort: %v", err)
		}
		host := inventory.NewHost(hostname)
		host.Variables["gear_ssh_port"] = port
		cache := NewCache(&cli.Config{SSHUser: "test", InsecureHostKeys: true})
		t.Cleanup(func() { cache.Close(context.Background()) })
		conn, err := cache.For(host).Connect(t.Context(), "")
		if err != nil {
			t.Fatalf("Connect: %v", err)
		}

		resp := conn.Execute(t.Context(), "true", Capture{})

		var refused *ssh.OpenChannelError
		if !errors.As(resp.Error, &refused) {
			t.Errorf("Error = %v, want *ssh.OpenChannelError", resp.Error)
		}
		if err := cache.For(host).Err(); err != nil {
			t.Errorf("Err() = %v after a refused channel, want nil", err)
		}
	})
}
