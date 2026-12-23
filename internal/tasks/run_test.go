package tasks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/events/render"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook/state"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/templar"
)

// collectSink records every event published to it, safe for the
// concurrent delivery the bus itself already serializes through Run - a
// mutex guards only the slice a test reads back afterward.
type collectSink struct {
	mu   sync.Mutex
	logs []events.Event
}

func (s *collectSink) Handle(env events.Envelope) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logs = append(s.logs, env.Event)
}

func (s *collectSink) events() []events.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]events.Event, len(s.logs))
	copy(out, s.logs)
	return out
}

// newTestRunState builds a run-scoped state with the given hosts, all
// local - IsLocal() is forced via gear_connection, not the name, so a test
// can use more than one "localhost".
func newTestRunState(t *testing.T, sink events.Sink, hostNames ...string) *state.RunState {
	t.Helper()
	inv := inventory.NewInventory()
	hosts := make(map[string]*inventory.Host, len(hostNames))
	for _, name := range hostNames {
		h := inventory.NewHost(name)
		h.Variables["gear_connection"] = "local"
		hosts[name] = h
		inv.Hosts[name] = h
	}
	// rs.Inventory holds every declared host, status.Hosts only this
	// play's live subset - delegate_to (D10) must resolve against the
	// former even when a test's play only selects some of them.
	rs := state.NewRunState(&cli.Flags{Forks: 10}, &cli.Config{}, inv, sink)
	t.Cleanup(rs.Stop)

	for _, name := range hostNames {
		rs.Runtime[name] = make(map[string]interface{})
	}
	rs.Status = state.NewRunStatus(hosts, inventory.PlayVars{}, rs.Runtime)
	return rs
}

func unreachableRunState(t *testing.T, sink events.Sink) *state.RunState {
	t.Helper()
	rs := newTestRunState(t, sink, "unreachable")
	host := rs.Status.Hosts["unreachable"]
	host.Variables["gear_connection"] = "ssh"
	host.Variables["gear_ssh_private_key"] = filepath.Join(t.TempDir(), "missing")
	return rs
}

func shellModule(t *testing.T, cmd string) *modules.Shell {
	t.Helper()
	m, err := modules.NewShell(cmd)
	if err != nil {
		t.Fatalf("NewShell: %v", err)
	}
	return m
}

// matchedModule always reports IsMatched - a no-op task, used where the
// test only cares about the banner or the host fan-out, not the verdict.
type matchedModule struct{}

func (matchedModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	return &exchange.TaskRequest{Type: exchange.IsMatched}, nil
}
func (matchedModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (matchedModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (matchedModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (matchedModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}

func TestRunTaskBannerIsEmittedVerbatim(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")

	task := &Task{Name: "deploy {{ .version }}", Module: matchedModule{}}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}
	rs.Stop() // drain the bus before reading the sink back

	var banners []string
	for _, e := range sink.events() {
		if b, ok := e.(events.TaskBanner); ok {
			banners = append(banners, b.Task)
		}
	}
	if len(banners) != 1 || banners[0] != "deploy {{ .version }}" {
		t.Fatalf("banners = %v, want exactly one unrendered %q", banners, "deploy {{ .version }}")
	}
}

func TestRunTaskItemsFromInlineList(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")

	task := &Task{
		Name:   "fan out",
		Module: matchedModule{},
		With:   &modules.With{Items: &modules.ItemsSpec{Literal: []interface{}{"a", "b", "c"}}},
	}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}
	rs.Stop()

	count := 0
	for _, e := range sink.events() {
		if _, ok := e.(events.TaskStatus); ok {
			count++
		}
	}
	if count != 3 {
		t.Fatalf("got %d TaskStatus events, want 3 (one per item)", count)
	}
}

func TestRunTaskItemsFromVariable(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")
	// with.items is resolved per host against that host's own current
	// variables (D15), not a play-wide list, so a prior save is what
	// exposes my_list to the task's items resolution.
	rs.Save("localhost", map[string]interface{}{"my_list": []interface{}{"x", "y"}})

	task := &Task{
		Name:   "fan out",
		Module: matchedModule{},
		With:   &modules.With{Items: &modules.ItemsSpec{VarName: "my_list"}},
	}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}
	rs.Stop()

	count := 0
	for _, e := range sink.events() {
		if _, ok := e.(events.TaskStatus); ok {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("got %d TaskStatus events, want 2 (one per resolved item)", count)
	}
}

func TestTasksRunPreTaskFailurePropagates(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")

	failing := &alwaysFailModule{failErr: errors.New("boom")}
	preTasks := Tasks{{Name: "boom", Module: failing}}

	err := preTasks.Run(t.Context(), rs)
	if err == nil {
		t.Fatal("expected Tasks.Run to propagate the task's failure, not swallow it")
	}
}

func TestRunTaskAbortsOnceAllHostsFailed(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")
	rs.Status.FailedHosts["localhost"] = rs.Status.Hosts["localhost"]

	task := &Task{Name: "unreachable", Module: matchedModule{}}
	err := task.Run(t.Context(), rs)
	if err == nil {
		t.Fatal("expected an error: every host in the play has already failed")
	}
	var noHosts *NoLiveHostsError
	if !errors.As(err, &noHosts) {
		t.Fatalf("got %T: %v, want *NoLiveHostsError", err, err)
	}
}

// recordingModule captures the vars it was queried with, so a test can
// assert what Task.Run actually handed the module - gear_sudo, item, and so
// on - without a real connection.
type recordingModule struct {
	mu      sync.Mutex
	queried []map[string]interface{}
}

func (m *recordingModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	m.mu.Lock()
	m.queried = append(m.queried, vars)
	m.mu.Unlock()
	return &exchange.TaskRequest{Type: exchange.IsMatched}, nil
}
func (m *recordingModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *recordingModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *recordingModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *recordingModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}

func TestRunTaskSudoResolvesIntoVars(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")
	rs.ParsedFlags.Sudo = "alice"
	rs.Status.PlaySudo = modules.SudoUser("bob")

	recorder := &recordingModule{}
	task := &Task{Name: "whoami", Module: recorder, With: &modules.With{Sudo: modules.SudoUser("carol")}}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}

	if len(recorder.queried) != 1 {
		t.Fatalf("module queried %d times, want 1", len(recorder.queried))
	}
	if got := recorder.queried[0]["gear_sudo"]; got != "carol" {
		t.Fatalf("gear_sudo = %v, want task-level %q to win", got, "carol")
	}
}

func TestRunTaskConditionFalseSkipsWithoutQueryingModule(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")

	condition, err := templar.ParseCondition("false")
	if err != nil {
		t.Fatalf("ParseCondition: %v", err)
	}
	recorder := &recordingModule{}
	task := &Task{Name: "never runs", Module: recorder, condition: condition}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}
	rs.Stop()

	if len(recorder.queried) != 0 {
		t.Fatalf("module queried %d times, want 0 - condition was false", len(recorder.queried))
	}
	skipped := 0
	for _, e := range sink.events() {
		if ts, ok := e.(events.TaskStatus); ok && ts.Verdict == events.VerdictSkipped {
			skipped++
		}
	}
	if skipped != 1 {
		t.Fatalf("got %d skipped TaskStatus events, want 1", skipped)
	}
}

// A slow host waits for a different host to enter the following task.
type barrierModule struct {
	matchedModule
	query func(context.Context, map[string]any) error
}

func (m barrierModule) Query(ctx context.Context, _ connection.Connection, vars map[string]any) (*exchange.TaskRequest, error) {
	return &exchange.TaskRequest{Type: exchange.IsMatched}, m.query(ctx, vars)
}

func TestHostOrderCrossesRoleBoundary(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "slow", "fast")
	rs.Status.PlayExecutionOrder = engine.HostOrder
	rs.Status.HostVariables["slow"]["slow"] = true
	advanced := make(chan struct{})
	first := barrierModule{query: func(ctx context.Context, vars map[string]any) error {
		if vars["section"] != "play" {
			t.Errorf("first section = %v", vars["section"])
		}
		if vars["slow"] == true {
			select {
			case <-advanced:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	}}
	second := barrierModule{query: func(ctx context.Context, vars map[string]any) error {
		if vars["section"] != "role" {
			t.Errorf("second section = %v", vars["section"])
		}
		if vars["slow"] != true {
			close(advanced)
		}
		return nil
	}}
	list := Tasks{{Name: "first", Module: first}}.Scoped("", map[string]any{"section": "play"}, nil, nil, nil)
	list = append(list, Tasks{{Name: "second", Module: second}}.Scoped("db", map[string]any{"section": "role"}, nil, nil, nil)...)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := list.Run(ctx, rs); err != nil {
		t.Fatal(err)
	}
	if len(rs.Status.FailedHosts) != 0 {
		t.Errorf("failed hosts = %v", rs.Status.FailedHosts)
	}
	rs.Stop()
	var banners int
	for _, e := range sink.events() {
		if _, ok := e.(events.TaskBanner); ok {
			banners++
		}
	}
	if banners != 2 {
		t.Errorf("banners = %d, want 2", banners)
	}
}

// TestPrepareRecursivelyMergesScopeDefaultsWithHostVars proves (D17-D18) a
// task sees scope defaults recursively merged with its host's resolved
// variables: a host value overrides only the colliding nested key, its
// untouched siblings and the host's own unrelated top-level keys survive,
// and the original maps are left untouched for the next host or task.
func TestPrepareRecursivelyMergesScopeDefaultsWithHostVars(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "only")
	rs.Status.HostVariables["only"]["server"] = map[string]any{"host": "host-value", "port": 22}
	rs.Status.HostVariables["only"]["untouched"] = "from-host"

	var captured map[string]any
	module := barrierModule{query: func(ctx context.Context, vars map[string]any) error {
		captured = vars
		return nil
	}}
	defaults := map[string]any{"server": map[string]any{"port": 2222, "note": "from-role"}}
	list := Tasks{{Name: "check", Module: module}}.Scoped("db", defaults, nil, nil, nil)
	if err := list.Run(t.Context(), rs); err != nil {
		t.Fatal(err)
	}
	rs.Stop()

	server, ok := captured["server"].(map[string]any)
	if !ok {
		t.Fatalf("vars[server] = %#v, want a map", captured["server"])
	}
	if server["host"] != "host-value" {
		t.Errorf("server[host] = %v, want host vars to win over absent role key", server["host"])
	}
	if server["port"] != 22 {
		t.Errorf("server[port] = %v, want host vars (22) to beat role defaults (2222)", server["port"])
	}
	if server["note"] != "from-role" {
		t.Errorf("server[note] = %v, want the role-only sibling key preserved", server["note"])
	}
	if captured["untouched"] != "from-host" {
		t.Errorf("vars[untouched] = %v, want the host-only top-level key preserved", captured["untouched"])
	}
	if defaults["server"].(map[string]any)["port"] != 2222 {
		t.Fatal("merging into vars mutated the scope's own defaults map")
	}
}

func TestAllConnectionsFail(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "missing")
	host := rs.Status.Hosts["missing"]
	host.Variables["gear_connection"] = "ssh"
	host.Variables["gear_ssh_private_key"] = filepath.Join(t.TempDir(), "missing")
	task := Task{Name: "connect", Module: matchedModule{}}
	var noHosts *NoLiveHostsError
	if err := task.Run(t.Context(), rs); !errors.As(err, &noHosts) {
		t.Errorf("Task.Run = %v, want NoLiveHostsError", err)
	}
	rs.Stop()
	var failures int
	for _, e := range sink.events() {
		switch e.(type) {
		case events.HostConnectFailed:
			failures++
		case events.TaskFailed:
			t.Error("connection failure counted twice")
		}
	}
	if failures != 1 {
		t.Errorf("connection failures = %d, want 1", failures)
	}
}

// TestTaskOrderForksOneIsDeterministic is the ordering contract TICKET-016
// states: --forks 1 --execution-order task has no concurrency at all, so the
// rendered transcript of the same play against the same hosts must be
// byte-identical across repeated runs, regardless of map iteration order
// anywhere in the host or variable plumbing.
func TestTaskOrderForksOneIsDeterministic(t *testing.T) {
	var first string
	for i := 0; i < 100; i++ {
		var buf bytes.Buffer
		plain := render.NewPlain(&buf, &buf, 0)
		rs := newTestRunState(t, plain, "127.0.0.2", "localhost")
		rs.ParsedFlags.Forks = 1
		rs.Status.PlayExecutionOrder = engine.TaskOrder

		task := &Task{Name: "deploy", Module: matchedModule{}}
		if err := task.Run(t.Context(), rs); err != nil {
			t.Fatalf("run %d: Task.Run: %v", i, err)
		}
		rs.Stop()

		got := buf.String()
		if i == 0 {
			first = got
			a, b := strings.Index(got, "127.0.0.2"), strings.Index(got, "localhost")
			if a < 0 || b <= a {
				t.Fatalf("expected both hosts in lexical order, got %q", got)
			}
			continue
		}
		if got != first {
			t.Fatalf("run %d: transcript =\n%s\nwant (same as run 0):\n%s", i, got, first)
		}
	}
}

func TestWrappedConnectFailure(t *testing.T) {
	sink := &collectSink{}
	bus := events.New()
	bus.Subscribe(sink)
	cause := errors.New("dial")
	var failure error = &connectError{cause}
	publishOutcome(bus, engine.TaskOutcome{Err: fmt.Errorf("prepare: %w", failure)})
	bus.Close()
	bus.Run()
	got := sink.events()
	if len(got) != 1 || got[0] != (events.HostConnectFailed{Err: cause}) {
		t.Errorf("events = %#v, want one HostConnectFailed with dial error", got)
	}
}

// TestShellRunsUnderBothStrategies runs the same shell task across two
// hosts under task order and then host order, asserting both complete
// with the command's real exit code either way.
func TestShellRunsUnderBothStrategies(t *testing.T) {
	for _, strategy := range []engine.Strategy{engine.TaskOrder, engine.HostOrder} {
		t.Run(strategy.String(), func(t *testing.T) {
			sink := &collectSink{}
			rs := newTestRunState(t, sink, "alpha", "beta")
			rs.Status.PlayExecutionOrder = strategy

			task := &Task{Name: "run under " + strategy.String(), Module: shellModule(t, "exit 7")}
			if err := task.Run(t.Context(), rs); err == nil {
				t.Fatal("expected Task.Run to report both hosts failed (rc=7, the shell default)")
			}
			if len(rs.Status.FailedHosts) != 2 {
				t.Fatalf("FailedHosts = %v, want both alpha and beta", rs.Status.FailedHosts)
			}
		})
	}
}
