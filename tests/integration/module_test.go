//go:build integration

// The permanent module contract (D30) runs every scenario on both sources
// and in both execution orders. Each run owns a fresh remote directory,
// exposed to playbooks as the host variable "dir".

package integration_test

import (
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/tasks"
)

var sources = []string{"web01", "web02"}

type fixture struct {
	cfg   *cli.Config
	hosts string
	order string
	env   suiteEnv
	dirs  map[string]string
}

// forBothOrders runs scenario once per execution order, each with its own
// empty directory on every source.
func forBothOrders(t *testing.T, scenario func(t *testing.T, f fixture)) {
	t.Helper()
	for _, order := range []string{"task", "host"} {
		t.Run(order, func(t *testing.T) { scenario(t, newFixture(t, order)) })
	}
}

func newFixture(t *testing.T, order string) fixture {
	t.Helper()
	env := loadSuiteEnv(t)
	f := fixture{
		cfg:   &cli.Config{SSHUser: "gear", SSHKeyPath: env.KeyPath, KnownHostsPath: env.KnownHosts},
		order: order,
		env:   env,
		dirs:  make(map[string]string),
	}
	var hosts strings.Builder
	hosts.WriteString("targets:\n  hosts:\n")
	for _, role := range sources {
		tgt := env.find(t, role)
		host, port, err := net.SplitHostPort(tgt.Addr)
		if err != nil {
			t.Fatal(err)
		}
		dir := f.newDir(t, role)
		fmt.Fprintf(&hosts, "    %s:\n      vars: {gear_ssh_hostname: %q, gear_ssh_port: %q, dir: %q}\n", role, host, port, dir)
	}
	f.hosts = hosts.String()
	return f
}

func (f fixture) newDir(t *testing.T, role string) string {
	t.Helper()
	dir := fmt.Sprintf("/home/gear/%s/%s", role, rand.Text())
	f.exec(t, role, "install", "-d", "-o", "gear", "-g", "gear", dir)
	f.dirs[role] = dir
	t.Cleanup(func() {
		f.exec(t, role, "rm", "-rf", dir)
	})
	return dir
}

// exec observes or disturbs a target without going through Gear.
func (f fixture) exec(t *testing.T, role string, args ...string) string {
	t.Helper()
	out, err := docker(append([]string{"exec", f.env.find(t, role).ID}, args...)...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// snapshot captures names, types, permissions, ownership, sizes and
// modification times below the host's directory, so any write shows.
func (f fixture) snapshot(t *testing.T, role string) string {
	t.Helper()
	return f.exec(t, role, "find", f.dirs[role], "-printf", `%p %y %m %u %g %s %T@\n`)
}

func (f fixture) try(t *testing.T, book string, args ...string) (transcript, error) {
	t.Helper()
	return tryPlay(t, f.cfg, f.hosts, book, append([]string{"--execution-order", f.order}, args...)...)
}

func (f fixture) run(t *testing.T, book string, args ...string) transcript {
	t.Helper()
	got, err := f.try(t, book, args...)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return got
}

// untouched runs observe and fails if it wrote anything on any source.
func (f fixture) untouched(t *testing.T, observe func()) {
	t.Helper()
	before := make(map[string]string, len(sources))
	for _, host := range sources {
		before[host] = f.snapshot(t, host)
	}
	observe()
	for _, host := range sources {
		if after := f.snapshot(t, host); after != before[host] {
			t.Errorf("%s: check mode changed the target:\n%s\nwas:\n%s", host, after, before[host])
		}
	}
}

// failEverywhere runs a book that must leave no host alive.
func (f fixture) failEverywhere(t *testing.T, book string, args ...string) transcript {
	t.Helper()
	got, err := f.try(t, book, args...)
	var no_hosts *tasks.NoLiveHostsError
	if !errors.As(err, &no_hosts) {
		t.Fatalf("Run = %v, want no live hosts", err)
	}
	return got
}

// one returns the only event of type E that host produced for task.
func one[E events.Event](t *testing.T, got transcript, host, task string) E {
	t.Helper()
	var found []E
	for _, env := range got.all {
		e, ok := env.Event.(E)
		if !ok {
			continue
		}
		if h, name := origin(env.Event); h == host && name == task {
			found = append(found, e)
		}
	}
	if len(found) != 1 {
		var zero E
		t.Fatalf("%s/%q produced %d %T events, want 1; events: %+v", host, task, len(found), zero, got.all)
	}
	return found[0]
}

func origin(e events.Event) (host, task string) {
	switch e := e.(type) {
	case events.TaskStatus:
		return e.Host, e.Task
	case events.TaskCheckStatus:
		return e.Host, e.Task
	case events.TaskFailed:
		return e.Host, e.Task
	case events.TaskEcho:
		return e.Host, e.Task
	case events.TaskDebug:
		return e.Host, e.Task
	}
	return "", ""
}

// saved returns what a !debug task selected from the host's variables.
func saved(t *testing.T, got transcript, host, task, path string) map[string]any {
	t.Helper()
	value := one[events.TaskDebug](t, got, host, task).Vars[path]
	result, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("%s: %s = %#v, want a saved result", host, path, value)
	}
	return result
}
