package connection

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/inventory"
	"golang.org/x/crypto/ssh"
)

func TestSSHKeepalive(t *testing.T) {
	const interval = 200 * time.Millisecond
	// connect returns a target whose server passes its nth keepalive, counting
	// from one, to answer.
	connect := func(t *testing.T, answer func(n int, probe *ssh.Request)) (*Cache, *Target, *atomic.Int32) {
		t.Helper()
		config := &ssh.ServerConfig{NoClientAuth: true}
		config.AddHostKey(newTestEd25519Signer(t))
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listening: %v", err)
		}
		t.Cleanup(func() { listener.Close() })
		sessions := new(atomic.Int32)
		go func() {
			peer, err := listener.Accept()
			if err != nil {
				return
			}
			_, channels, requests, err := ssh.NewServerConn(peer, config)
			if err != nil {
				return
			}
			go func() {
				n := 0
				for probe := range requests {
					n++
					answer(n, probe)
				}
			}()
			for opened := range channels {
				sessions.Add(1)
				channel, sessionRequests, err := opened.Accept()
				if err != nil {
					return
				}
				go handleSession(channel, sessionRequests)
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
		target := cache.For(host)
		target.conn.(*SSH).keepaliveInterval = interval
		if _, err := target.Connect(t.Context(), ""); err != nil {
			t.Fatalf("Connect: %v", err)
		}
		return cache, target, sessions
	}

	t.Run("probes every 15 seconds by default", func(t *testing.T) {
		conn := NewSSH(inventory.NewHost("web"), &cli.Config{})

		if conn.keepaliveInterval != 15*time.Second || keepaliveMisses != 3 {
			t.Errorf("interval = %v with %d misses, want 15s with 3", conn.keepaliveInterval, keepaliveMisses)
		}
	})

	t.Run("keeps a quiet command on a responsive peer", func(t *testing.T) {
		var probes atomic.Int32
		_, target, _ := connect(t, func(_ int, probe *ssh.Request) {
			probes.Add(1)
			// Declining is a reply too.
			probe.Reply(false, nil)
		})

		resp := target.Execute(t.Context(), "sleep 1.5; echo alive", "", Capture{})

		if resp.Error != nil || resp.CommandResult.Out != "alive\n" {
			t.Errorf("Execute: out=%q error=%v, want the command to finish", resp.CommandResult.Out, resp.Error)
		}
		if err := target.Err(); err != nil {
			t.Errorf("Err() = %v, want nil", err)
		}
		if got := probes.Load(); got <= keepaliveMisses {
			t.Errorf("probes = %d, want more than %d across the command", got, keepaliveMisses)
		}
	})

	// Two late replies in a row miss four intervals in total, which withdraws
	// the peer unless the first reply cleared the count.
	t.Run("clears missed intervals on a reply", func(t *testing.T) {
		recovered := make(chan struct{})
		_, target, _ := connect(t, func(n int, probe *ssh.Request) {
			if n <= 2 {
				time.Sleep(2*interval + interval/2)
			}
			probe.Reply(false, nil)
			if n == 3 {
				close(recovered)
			}
		})

		select {
		case <-recovered:
		case <-time.After(5 * time.Second):
			t.Fatalf("no third probe, Err() = %v", target.Err())
		}

		if err := target.Err(); err != nil {
			t.Errorf("Err() = %v after two late replies, want nil", err)
		}
	})

	t.Run("withdraws an idle unresponsive peer", func(t *testing.T) {
		start := time.Now()
		cache, target, sessions := connect(t, func(int, *ssh.Request) {})

		for target.Err() == nil {
			if time.Since(start) > 5*time.Second {
				t.Fatal("silent peer never withdrawn")
			}
			time.Sleep(time.Millisecond)
		}
		elapsed := time.Since(start)
		first, again := cache.Unreported(), cache.Unreported()
		resp := target.Execute(t.Context(), "true", "", Capture{})

		// One interval to send the probe, then three without its reply.
		if elapsed < 4*interval {
			t.Errorf("withdrawn after %v, want at least %v", elapsed, 4*interval)
		}
		var silent *UnresponsiveError
		if len(first) != 1 || !errors.As(first[0], &silent) {
			t.Fatalf("Unreported() = %v, want one unresponsive peer", first)
		}
		if len(again) != 0 {
			t.Errorf("second Unreported() = %v, want the loss returned once", again)
		}
		var withdrawn *WithdrawnError
		if !errors.As(resp.Error, &withdrawn) || sessions.Load() != 0 {
			t.Errorf("Execute = %v with %d sessions, want *WithdrawnError and none", resp.Error, sessions.Load())
		}
	})
}

func TestSSHKeepaliveShutdown(t *testing.T) {
	// connect returns a target whose server never answers a keepalive. probed
	// closes on the first one. A "drop" command loses its session without an
	// exit status and any other command runs until the client gives up on it.
	connect := func(t *testing.T) (cache *Cache, target *Target, probed chan struct{}, submitted *atomic.Int32) {
		t.Helper()
		config := &ssh.ServerConfig{NoClientAuth: true}
		config.AddHostKey(newTestEd25519Signer(t))
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listening: %v", err)
		}
		t.Cleanup(func() { listener.Close() })
		probed, submitted = make(chan struct{}), new(atomic.Int32)
		go func() {
			peer, err := listener.Accept()
			if err != nil {
				return
			}
			_, channels, requests, err := ssh.NewServerConn(peer, config)
			if err != nil {
				return
			}
			go func() {
				if _, ok := <-requests; ok {
					close(probed)
				}
				for range requests {
				}
			}()
			for opened := range channels {
				channel, sessionRequests, err := opened.Accept()
				if err != nil {
					return
				}
				go func() {
					defer channel.Close()
					for req := range sessionRequests {
						if req.Type != "exec" {
							continue
						}
						submitted.Add(1)
						req.Reply(true, nil)
						var payload struct{ Command string }
						ssh.Unmarshal(req.Payload, &payload)
						if payload.Command == "drop" {
							return
						}
					}
				}()
			}
		}()
		hostname, port, err := net.SplitHostPort(listener.Addr().String())
		if err != nil {
			t.Fatalf("SplitHostPort: %v", err)
		}
		host := inventory.NewHost(hostname)
		host.Variables["gear_ssh_port"] = port
		cache = NewCache(&cli.Config{SSHUser: "test", InsecureHostKeys: true})
		t.Cleanup(func() { cache.Close(context.Background()) })
		target = cache.For(host)
		target.conn.(*SSH).keepaliveInterval = 200 * time.Millisecond
		if _, err := target.Connect(t.Context(), ""); err != nil {
			t.Fatalf("Connect: %v", err)
		}
		return cache, target, probed, submitted
	}
	stopped := func(t *testing.T, target *Target) {
		t.Helper()
		select {
		case <-target.conn.(*SSH).watched:
		default:
			t.Error("keepalive worker still running after Close")
		}
	}

	// A dropped session sends Execute to ask the server for a reply, which
	// waits behind the unanswered keepalive.
	for _, tt := range []struct{ name, command string }{
		{name: "expiry releases a running command", command: "hang"},
		{name: "expiry releases a queued request", command: "drop"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cache, target, _, submitted := connect(t)
			// The caller's deadline only stops a hung test.
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			first := target.Execute(ctx, tt.command, "", Capture{})
			later := target.Execute(ctx, tt.command, "", Capture{})
			unreported := cache.Unreported()
			cache.Close(ctx)

			var lost *LostError
			var silent *UnresponsiveError
			if !errors.As(first.Error, &lost) || !errors.As(first.Error, &silent) {
				t.Fatalf("Execute = %v, want *LostError for an unresponsive peer", first.Error)
			}
			var withdrawn *WithdrawnError
			if !errors.As(later.Error, &withdrawn) || withdrawn.Cause != error(lost) {
				t.Errorf("later Execute = %v, want *WithdrawnError carrying the first cause", later.Error)
			}
			if got := submitted.Load(); got != 1 {
				t.Errorf("submissions = %d, want the command never replayed", got)
			}
			if len(unreported) != 0 {
				t.Errorf("Unreported() = %v, want the command to have reported the loss", unreported)
			}
			stopped(t, target)
		})
	}

	t.Run("cancellation is not a lost peer", func(t *testing.T) {
		cache, target, probed, _ := connect(t)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		go func() {
			select {
			case <-probed:
				cancel()
			case <-ctx.Done():
			}
		}()

		resp := target.Execute(ctx, "hang", "", Capture{})
		err := target.Err()
		cache.Close(t.Context())

		if !errors.Is(resp.Error, context.Canceled) || err != nil {
			t.Errorf("Execute = %v and Err() = %v, want only the cancellation", resp.Error, err)
		}
		stopped(t, target)
	})

	t.Run("close releases a blocked probe", func(t *testing.T) {
		cache, target, probed, _ := connect(t)
		select {
		case <-probed:
		case <-time.After(5 * time.Second):
			t.Fatal("no keepalive probe before close")
		}

		cache.Close(t.Context())

		stopped(t, target)
		if err := target.Err(); err != nil {
			t.Errorf("Err() = %v after a normal close, want nil", err)
		}
	})
}
