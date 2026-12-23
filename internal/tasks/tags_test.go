package tasks

import (
	"errors"
	"slices"
	"testing"

	"github.com/smahm006/gear/internal/expression"
	"github.com/smahm006/gear/internal/tasks/modules"
)

func taskWithTags(name string, tags ...string) *Task {
	return &Task{
		Name: name,
		With: &modules.With{Tags: tags},
	}
}

func buildTasks() []*Task {
	return []*Task{
		taskWithTags("install", "deploy", "web"),
		taskWithTags("restart", "deploy"),
		taskWithTags("backup", "db"),
		{Name: "untagged", With: &modules.With{}},
	}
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

func TestGetTasksGivenTags(t *testing.T) {
	all := buildTasks()

	tests := []struct {
		name string
		tags string
		want []string
	}{
		{name: "single tag matches only tagged tasks, not by name", tags: "deploy", want: []string{"install", "restart"}},
		{name: "and intersection", tags: "deploy AND web", want: []string{"install"}},
		{name: "or union", tags: "web OR db", want: []string{"install", "backup"}},
		{name: "not", tags: "NOT deploy", want: []string{"backup", "untagged"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := selectTasks(tc.tags, all)
			if err != nil {
				t.Fatalf("selectTasks(%q): %v", tc.tags, err)
			}
			gotNames := names(got)
			if !slices.Equal(gotNames, tc.want) {
				t.Errorf("selectTasks(%q) = %v, want %v", tc.tags, gotNames, tc.want)
			}
		})
	}
}

func TestGetTasksGivenTagsEmptyIntersectionIsNotAnError(t *testing.T) {
	all := buildTasks()
	got, err := selectTasks("deploy AND db", all)
	if err != nil {
		t.Fatalf("selectTasks: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("selectTasks(\"deploy AND db\") = %v, want empty", names(got))
	}
}

func TestGetTasksGivenTagsUnknownNameIsError(t *testing.T) {
	all := buildTasks()
	_, err := selectTasks("nope", all)
	if err == nil {
		t.Fatal("expected an error for an unknown tag")
	}
	var tagsErr *TagsValidationError
	if !errors.As(err, &tagsErr) {
		t.Fatalf("expected *TagsValidationError, got %T: %v", err, err)
	}
	var unknown *expression.UnknownNameError
	if !errors.As(tagsErr.Err, &unknown) {
		t.Fatalf("expected *expression.UnknownNameError, got %T: %v", tagsErr.Err, tagsErr.Err)
	}
}

func TestGetTasksGivenTagsMatchesTagNotTaskName(t *testing.T) {
	all := buildTasks()
	// "install" is a task name, not a tag anyone carries - it must be
	// rejected as unknown, not silently matched against task.Name.
	_, err := selectTasks("install", all)
	if err == nil {
		t.Fatal("expected an error: \"install\" is a task name, not a tag")
	}
}

func TestRoleTagSelectsItsTasksAndNothingElse(t *testing.T) {
	roleTasks := Tasks{taskWithTags("install"), taskWithTags("restart")}.Scoped("web", nil, []string{"deploy"}, nil, nil)
	other := taskWithTags("backup", "db")
	all := append(Tasks{}, roleTasks...)
	all = append(all, other)

	got, err := selectTasks("deploy", all)
	if err != nil {
		t.Fatalf("selectTasks: %v", err)
	}
	if !slices.Equal(names(got), []string{"install", "restart"}) {
		t.Errorf("selectTasks(deploy) = %v, want only the role's tasks", names(got))
	}

	// A role tag is a known name even though no task declares it on its
	// own with.tags - it must never raise unknown name.
	if _, err := selectTasks("deploy AND db", all); err != nil {
		t.Fatalf("deploy AND db: %v", err)
	}
}

func TestRoleTagCombinesWithTaskTagUnderAndOrNot(t *testing.T) {
	roleTasks := Tasks{taskWithTags("install", "web"), taskWithTags("restart")}.Scoped("web", nil, []string{"deploy"}, nil, nil)
	backup := taskWithTags("backup", "db")
	all := append(Tasks{}, roleTasks...)
	all = append(all, backup)

	tests := []struct {
		name string
		tags string
		want []string
	}{
		{name: "and", tags: "deploy AND web", want: []string{"install"}},
		{name: "or", tags: "deploy OR db", want: []string{"install", "restart", "backup"}},
		{name: "not", tags: "NOT deploy", want: []string{"backup"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := selectTasks(tc.tags, all)
			if err != nil {
				t.Fatalf("selectTasks(%q): %v", tc.tags, err)
			}
			if !slices.Equal(names(got), tc.want) {
				t.Errorf("selectTasks(%q) = %v, want %v", tc.tags, names(got), tc.want)
			}
		})
	}
}

func TestSameRoleUsedTwiceWithDifferentTagsStaysDistinct(t *testing.T) {
	first := Tasks{taskWithTags("deploy")}.Scoped("web", nil, []string{"blue"}, nil, nil)
	second := Tasks{taskWithTags("deploy")}.Scoped("web", nil, []string{"green"}, nil, nil)
	all := append(Tasks{}, first...)
	all = append(all, second...)

	blue, err := selectTasks("blue", all)
	if err != nil {
		t.Fatalf("selectTasks(blue): %v", err)
	}
	if len(blue) != 1 || blue[0] != all[0] {
		t.Errorf("selectTasks(blue) selected %v, want only the first invocation", blue)
	}

	green, err := selectTasks("green", all)
	if err != nil {
		t.Fatalf("selectTasks(green): %v", err)
	}
	if len(green) != 1 || green[0] != all[1] {
		t.Errorf("selectTasks(green) selected %v, want only the second invocation", green)
	}
}

func TestTagsDistinguishRepeatedNames(t *testing.T) {
	all := Tasks{taskWithTags("same", "skip"), taskWithTags("same", "keep"), taskWithTags("", "keep"), taskWithTags("", "skip")}
	got, err := selectTasks("keep", all)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, all[1:3]) {
		t.Errorf("selected %v, want only the two tagged tasks", got)
	}
}
