package tasks

import (
	"slices"
	"testing"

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
