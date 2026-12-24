// Package roles loads reusable task lists from role directories. Each
// invocation binds its own variables and tags, so a play can use the same
// role more than once with different settings.
package roles

import (
	"path/filepath"
	"slices"

	"github.com/smahm006/gear/internal/tasks"
	"github.com/smahm006/gear/internal/variables"
	"github.com/smahm006/gear/internal/yamlx"
)

// Definition contains only the fields accepted in role.yml.
type Definition struct {
	Name     string         `yaml:"name"`
	Defaults map[string]any `yaml:"defaults"`
	Vars     map[string]any `yaml:"vars"`
	Tags     []string       `yaml:"tags"`
	Tasks    []string       `yaml:"tasks"`
	Handlers []string       `yaml:"handlers"`
}

// Role represents one playbook invocation. Its directory name identifies
// it in events even when role.yml supplies a descriptive name.
type Role struct {
	Name       string
	Path       string
	definition Definition
	vars       map[string]any
	tags       []string
	loaded     tasks.Tasks
	// handlers is private to this role invocation.
	handlers tasks.Tasks
}

// NewRole records the variables and tags supplied by the play.
func NewRole(name string, vars map[string]any, tags []string) *Role {
	return &Role{Name: name, vars: vars, tags: tags}
}

// ScopedTasks binds the invocation's merged defaults, tags and visible handlers.
func (r *Role) ScopedTasks(play_defaults map[string]any, playHandlers tasks.Tasks) tasks.Tasks {
	return r.loaded.Scoped(r.Name, r.scopedDefaults(play_defaults), r.Tags(), r.ScopedHandlers(play_defaults), playHandlers)
}

// ScopedHandlers applies the invocation's scope to its private handlers.
func (r *Role) ScopedHandlers(play_defaults map[string]any) tasks.Tasks {
	return r.handlers.Scoped(r.Name, r.scopedDefaults(play_defaults), r.Tags(), nil, nil)
}

// scopedDefaults merges play defaults, role defaults, role variables and invocation
// overrides in that order.
func (r *Role) scopedDefaults(play_defaults map[string]any) map[string]any {
	return variables.Merge(play_defaults, r.definition.Defaults, r.definition.Vars, r.vars)
}

// Load locates the role and loads its definition, tasks and handlers.
func (r *Role) Load(searchPath []string, playHandlers tasks.Tasks) error {
	dir, data, err := findRole(r.Name, searchPath)
	if err != nil {
		return err
	}
	r.Path = dir
	var definition Definition
	if err := yamlx.Unmarshal(filepath.Join(dir, "role.yml"), data, &definition); err != nil {
		return err
	}
	var handlers tasks.Tasks
	for _, handler := range definition.Handlers {
		var handlerTasks tasks.Tasks
		if err := handlerTasks.Load(filepath.Join(r.Path, "handlers", handler), true, nil, nil); err != nil {
			return err
		}
		handlers = append(handlers, handlerTasks...)
	}
	var loaded tasks.Tasks
	for _, file := range definition.Tasks {
		var list tasks.Tasks
		if err := list.Load(filepath.Join(r.Path, "tasks", file), false, handlers, playHandlers); err != nil {
			return err
		}
		loaded = append(loaded, list...)
	}
	r.definition, r.loaded, r.handlers = definition, loaded, handlers
	return nil
}

// Tags returns the invocation and definition tags in declaration order.
func (r *Role) Tags() []string {
	var out []string
	for _, tag := range slices.Concat(r.tags, r.definition.Tags) {
		if !slices.Contains(out, tag) {
			out = append(out, tag)
		}
	}
	return out
}
