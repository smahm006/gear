// Package tasks decodes tagged YAML tasks and prepares them for the engine.
// It separates shared modifiers from module parameters and binds role
// defaults and tags to each invocation.
package tasks

import (
	"os"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/templar"
	"github.com/smahm006/gear/internal/yamlx"
)

type Task struct {
	scope  *scope
	Name   string `yaml:"name"`
	Module engine.Module
	With   *modules.With `yaml:"with"`
	And    *modules.And  `yaml:"and"`
	// condition is with.condition, parsed and whitelist-validated once at
	// load time (D12) rather than reparsed for every host on every run.
	condition *templar.Condition
}

// splitTaskNode partitions value's mapping into a node holding only the
// task-wrapper keys and a node holding everything else, tagged the same as
// value so the module tag dispatch in decodeModule still sees it.
func splitTaskNode(value *yamlx.Node) (task, module *yamlx.Node) {
	task = &yamlx.Node{Kind: yamlx.MappingNode, Tag: "!!map", Line: value.Line, Column: value.Column}
	module = &yamlx.Node{Kind: yamlx.MappingNode, Tag: value.Tag, Line: value.Line, Column: value.Column}
	for i := 0; i+1 < len(value.Content); i += 2 {
		key, val := value.Content[i], value.Content[i+1]
		switch key.Value {
		case "name", "with", "and":
			task.Content = append(task.Content, key, val)
		default:
			module.Content = append(module.Content, key, val)
		}
	}
	return task, module
}

// UnmarshalYAML is called per task by the library's own slice decoding, so it
// has no access to the enclosing file's path or raw bytes. Errors raised here
// carry line and column but not a file path or source caret; Load's own
// top-level decode does carry all four.
func (t *Task) UnmarshalYAML(value *yamlx.Node) error {
	if value.Kind != yamlx.MappingNode {
		return yamlx.NewError(value, "expected a task mapping")
	}
	taskNode, moduleNode := splitTaskNode(value)

	var fields struct {
		Name string        `yaml:"name"`
		With *modules.With `yaml:"with"`
		And  *modules.And  `yaml:"and"`
	}
	if err := yamlx.Decode(taskNode, &fields); err != nil {
		return err
	}
	t.Name = fields.Name
	t.With = fields.With
	t.And = fields.And
	if t.With != nil && t.With.Condition != "" {
		condition, err := templar.ParseCondition(t.With.Condition)
		if err != nil {
			return err
		}
		t.condition = condition
	}
	m, err := decodeModule(moduleNode)
	if err != nil {
		return err
	}
	t.Module = m
	return nil
}

// items resolves t.With.Items, nil-safe for a task with no with: at all.
func (t *Task) items() *modules.ItemsSpec {
	if t.With == nil {
		return nil
	}
	return t.With.Items
}

type Tasks []*Task

// Load reads path as a task list and validates it against gear's
// handler rules (D11): handlers is true for a role's handlers/ file, false
// for everything else (pre, post, a role's own tasks/ files).
func (t *Tasks) Load(path string, handlers bool) error {
	yaml_data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := yamlx.Unmarshal(path, yaml_data, t); err != nil {
		return err
	}
	return Validate(*t, handlers)
}

// A scope belongs to one role invocation or one pre/post section.
// Hosts can advance through scopes independently.
type scope struct {
	role     string
	defaults map[string]any
	tags     []string
}

// Scoped binds a task list to its defaults and role-level tags without
// mutating the parsed tasks.
func (ts Tasks) Scoped(role string, defaults map[string]any, tags []string) Tasks {
	section := &scope{role: role, defaults: defaults, tags: tags}
	out := make(Tasks, len(ts))
	for i, t := range ts {
		task := *t
		task.scope = section
		out[i] = &task
	}
	return out
}
