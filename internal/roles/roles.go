// Package roles loads reusable task lists from role directories. Each
// invocation binds its own variables and tags, so a play can use the same
// role more than once with different settings.
package roles

import (
	"path/filepath"
	"slices"

	"github.com/smahm006/gear/internal/merge"
	"github.com/smahm006/gear/internal/tasks"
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
}

// NewRole records the variables and tags supplied by the play.
func NewRole(name string, vars map[string]any, tags []string) *Role {
	return &Role{Name: name, vars: vars, tags: tags}
}

// ScopedTasks binds the role's four fallback tiers before host variables
// apply, recursively merging each in increasing precedence so a role
// invocation can override a single nested key without discarding its
// siblings (D17-D18). This invocation's own vars isolate it from any other
// invocation of the same role in this playbook.
func (r *Role) ScopedTasks(play_defaults map[string]any) tasks.Tasks {
	return r.loaded.Scoped(r.Name, r.scopedDefaults(play_defaults), r.Tags())
}

// scopedDefaults merges play defaults, role defaults, role.yml vars and this
// invocation's own vars, weakest to strongest (D17 ranks 10-7), returning a
// fresh map that aliases none of its inputs.
func (r *Role) scopedDefaults(play_defaults map[string]any) map[string]any {
	defaults := merge.Layer(play_defaults, r.definition.Defaults)
	defaults = merge.Layer(defaults, r.definition.Vars)
	defaults = merge.Layer(defaults, r.vars)
	return defaults
}

// Load finds r in searchPath and reads its role.yml. Every
// handlers/ file named is loaded and validated now - a handler task
// missing subscribe fails here, before any host in this role is touched -
// even though the handler tasks themselves are not kept: notify always
// errors (D11), so nothing ever triggers one.
func (r *Role) Load(searchPath []string) error {
	dir, data, err := findRole(r.Name, searchPath)
	if err != nil {
		return err
	}
	r.Path = dir
	var definition Definition
	if err := yamlx.Unmarshal(filepath.Join(dir, "role.yml"), data, &definition); err != nil {
		return err
	}
	for _, handler := range definition.Handlers {
		var handlerTasks tasks.Tasks
		if err := handlerTasks.Load(filepath.Join(r.Path, "handlers", handler), true); err != nil {
			return err
		}
	}
	var loaded tasks.Tasks
	for _, file := range definition.Tasks {
		var list tasks.Tasks
		if err := list.Load(filepath.Join(r.Path, "tasks", file), false); err != nil {
			return err
		}
		loaded = append(loaded, list...)
	}
	r.definition, r.loaded = definition, loaded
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
