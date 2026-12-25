package tasks

import (
	"slices"
	"testing"

	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/templatex"
	"github.com/smahm006/gear/internal/yamlx"
)

func decodeTasks(t *testing.T, doc string) (Tasks, error) {
	t.Helper()
	var ts Tasks
	err := yamlx.Unmarshal("", []byte(doc), &ts)
	return ts, err
}

func mustDecodeTasks(t *testing.T, doc string) Tasks {
	t.Helper()
	ts, err := decodeTasks(t, doc)
	if err != nil {
		t.Fatalf("decodeTasks(%q): %v", doc, err)
	}
	return ts
}

// selectTasks projects Filter's set back onto all in declaration order -
// what the playbook loader does with it, and the shape these tests assert.
func selectTasks(tags string, all Tasks) (Tasks, error) {
	selected, err := all.Filter(tags)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(all), func(t *Task) bool { return !selected[t] }), nil
}

func names(tasks []*Task) []string {
	out := make([]string, len(tasks))
	for i, t := range tasks {
		out[i] = t.Name
	}
	return out
}

func shellModule(t *testing.T, cmd string) *modules.Shell {
	t.Helper()
	m, err := modules.NewShell(cmd)
	if err != nil {
		t.Fatalf("NewShell: %v", err)
	}
	return m
}

func taskFailedEventsFor(sink *eventSinkSpy, host string) []events.TaskFailed {
	var out []events.TaskFailed
	for _, e := range sink.events() {
		if f, ok := e.(events.TaskFailed); ok && f.Host == host {
			out = append(out, f)
		}
	}
	return out
}

// echoedTasks names the task behind each published echo, in order.
func echoedTasks(sink *eventSinkSpy) []string {
	var out []string
	for _, e := range sink.events() {
		if echo, ok := e.(events.TaskEcho); ok {
			out = append(out, echo.Task)
		}
	}
	return out
}

func decodeReport(t *testing.T, doc string) (*Report, error) {
	t.Helper()
	var r Report
	err := yamlx.Unmarshal("", []byte(doc), &r)
	return &r, err
}

func mustCondition(t *testing.T, expr string) *templatex.Condition {
	t.Helper()
	var holder struct {
		V yamlx.Node `yaml:"v"`
	}
	if err := yamlx.Unmarshal("", []byte("v: "+expr+"\n"), &holder); err != nil {
		t.Fatalf("decoding scalar %q: %v", expr, err)
	}
	c, err := parseReportExpr("test", &holder.V)
	if err != nil {
		t.Fatalf("parseReportExpr(%q): %v", expr, err)
	}
	return c
}
