package tasks

import (
	"errors"
	"slices"
	"testing"

	"github.com/smahm006/gear/internal/expression"
)

func TestTagSelection(t *testing.T) {
	t.Run("unknown name", func(t *testing.T) {
		// "install" is a task name that no task carries as a tag.
		all := buildTasks()

		_, err := selectTasks("install", all)

		var tagsErr *TagsValidationError
		if !errors.As(err, &tagsErr) {
			t.Fatalf("expected *TagsValidationError, got %T: %v", err, err)
		}
		var unknown *expression.UnknownNameError
		if !errors.As(tagsErr.Err, &unknown) {
			t.Fatalf("expected *expression.UnknownNameError, got %T: %v", tagsErr.Err, tagsErr.Err)
		}
	})

	t.Run("role tag", func(t *testing.T) {
		all := Tasks{taskWithTags("install"), taskWithTags("restart")}.Scoped("web", nil, []string{"deploy"}, nil, nil)
		all = append(all, taskWithTags("backup", "db"))

		got, err := selectTasks("deploy", all)
		// A role tag is a known name though no task declares it.
		none, noneErr := selectTasks("deploy AND db", all)

		if err != nil || !slices.Equal(names(got), []string{"install", "restart"}) {
			t.Errorf("selectTasks(deploy) = %v, %v, want only the role's tasks", names(got), err)
		}
		if noneErr != nil || len(none) != 0 {
			t.Errorf("selectTasks(deploy AND db) = %v, %v, want an empty selection", names(none), noneErr)
		}
	})

	for _, tc := range []struct {
		name, tags string
		want       []string
	}{
		{name: "role or task tag", tags: "deploy OR db", want: []string{"install", "restart", "backup"}},
		{name: "excluded role", tags: "NOT deploy", want: []string{"backup", "untagged"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			all := Tasks{taskWithTags("install", "web"), taskWithTags("restart")}.Scoped("web", nil, []string{"deploy"}, nil, nil)
			all = append(all, taskWithTags("backup", "db"), taskWithTags("untagged"))

			got, err := selectTasks(tc.tags, all)

			if err != nil || !slices.Equal(names(got), tc.want) {
				t.Errorf("selectTasks(%q) = %v, %v, want %v", tc.tags, names(got), err, tc.want)
			}
		})
	}

	t.Run("repeated role", func(t *testing.T) {
		all := Tasks{taskWithTags("deploy")}.Scoped("web", nil, []string{"blue"}, nil, nil)
		all = append(all, Tasks{taskWithTags("deploy")}.Scoped("web", nil, []string{"green"}, nil, nil)...)

		blue, err := selectTasks("blue", all)

		if err != nil || len(blue) != 1 || blue[0] != all[0] {
			t.Errorf("selectTasks(blue) = %v, %v, want only the first invocation", blue, err)
		}
	})
}

func TestGetTasksGivenTags(t *testing.T) {
	all := buildTasks()

	got, err := selectTasks("deploy AND web", all)

	if err != nil || !slices.Equal(names(got), []string{"install"}) {
		t.Errorf("selectTasks(deploy AND web) = %v, %v, want [install]", names(got), err)
	}
}

func TestRoleTagCombinesWithTaskTagUnderAndOrNot(t *testing.T) {
	all := Tasks{taskWithTags("install", "web"), taskWithTags("restart")}.Scoped("web", nil, []string{"deploy"}, nil, nil)
	all = append(all, taskWithTags("backup", "db"))

	got, err := selectTasks("deploy AND web", all)

	if err != nil || !slices.Equal(names(got), []string{"install"}) {
		t.Errorf("selectTasks(deploy AND web) = %v, %v, want [install]", names(got), err)
	}
}
