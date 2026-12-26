// Package tasks decodes tagged YAML tasks and prepares them for the engine.
// It separates shared modifiers from module parameters and binds role
// defaults and tags to each invocation.
package tasks

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/templatex"
	"github.com/smahm006/gear/internal/variables"
	"github.com/smahm006/gear/internal/yamlx"
)

// ErrMissingModuleTag reports a task without an explicit module tag.
var ErrMissingModuleTag = errors.New("task has no module tag, e.g. !shell")

// hasModuleTag reports whether tag names an explicit module, as opposed to
// a node's default resolved tag ("!!map", "!!str", "!!null", ...), which
// the YAML library always prefixes with "!!".
func hasModuleTag(tag string) bool {
	return tag != "" && !strings.HasPrefix(tag, "!!")
}

// normalizeTaskNode treats a bare module tag as an empty mapping.
func normalizeTaskNode(value *yamlx.Node) (*yamlx.Node, error) {
	switch value.Kind {
	case yamlx.MappingNode:
		if !hasModuleTag(value.Tag) {
			return nil, ErrMissingModuleTag
		}
		return value, nil
	case yamlx.ScalarNode:
		if !hasModuleTag(value.Tag) {
			return nil, ErrMissingModuleTag
		}
		if value.Value != "" {
			return nil, fmt.Errorf("task !%s: expected a mapping, got scalar %q", yamlx.NodeTag(value), value.Value)
		}
		return &yamlx.Node{Kind: yamlx.MappingNode, Tag: value.Tag, Line: value.Line, Column: value.Column}, nil
	default:
		return nil, errors.New("expected a task mapping")
	}
}

type Task struct {
	scope        *scope
	line, column int
	Name         string `yaml:"name"`
	Module       engine.Module
	// kind is the module's YAML tag.
	kind string
	// Block holds nested tasks for a structural block.
	Block *Block
	With  *modules.With `yaml:"with"`
	And   *modules.And  `yaml:"and"`
	// Output configures what is retained of a command's output.
	Output *modules.Output `yaml:"output"`
	// Save names the host variable that receives the final result.
	Save string `yaml:"save"`
	// Report overrides the module's default outcome.
	Report *Report `yaml:"report"`
	// condition is compiled once at load time.
	condition *templatex.Condition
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
		case "name", "with", "and", "output", "save", "report":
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
	normalized, err := normalizeTaskNode(value)
	if err != nil {
		return err
	}
	taskNode, moduleNode := splitTaskNode(normalized)

	var fields struct {
		Name   string          `yaml:"name"`
		With   *modules.With   `yaml:"with"`
		And    *modules.And    `yaml:"and"`
		Output *modules.Output `yaml:"output"`
		Save   string          `yaml:"save"`
		Report *Report         `yaml:"report"`
	}
	if err := yamlx.Decode(taskNode, &fields); err != nil {
		return err
	}
	t.line, t.column = value.Line, value.Column
	t.Name = fields.Name
	t.With = fields.With
	t.And = fields.And
	t.Output = fields.Output
	if variables.IsReserved(fields.Save) {
		return &ValidationError{Name: fields.Name, Err: fmt.Errorf("save name %q is reserved", fields.Save)}
	}
	t.Save = fields.Save
	t.Report = fields.Report
	if t.With != nil && t.With.Condition != "" {
		condition, err := templatex.ParseCondition(t.With.Condition)
		if err != nil {
			return err
		}
		t.condition = condition
	}
	if yamlx.NodeTag(normalized) == "block" {
		if t.And.HasRetryOrDelay() {
			return ErrBlockRetryNotAllowed
		}
		block := &Block{}
		if err := yamlx.Decode(moduleNode, block); err != nil {
			return err
		}
		t.Block = block
		return nil
	}
	m, err := decodeModule(moduleNode)
	if err != nil {
		return err
	}
	t.Module = m
	t.kind = yamlx.NodeTag(normalized)
	return nil
}

// items resolves t.With.Items, nil-safe for a task with no with: at all.
func (t *Task) items() *modules.ItemsSpec {
	if t.With == nil {
		return nil
	}
	return t.With.Items
}

// notify resolves t.And.Notify, nil-safe for a task with no and: at all.
func (t *Task) notify() string {
	if t.And == nil {
		return ""
	}
	return t.And.Notify
}

type Tasks []*Task

// Load reads a task list and validates subscriptions and notifications in its
// scope.
func (t *Tasks) Load(path string, handlers bool, roleHandlers, playHandlers Tasks) error {
	yaml_data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := yamlx.Unmarshal(path, yaml_data, t); err != nil {
		return err
	}
	if err := Validate(*t, handlers, roleHandlers, playHandlers); err != nil {
		return fmt.Errorf("%s:%w", path, err)
	}
	return nil
}

// ownCapture returns the task's explicit stdout policy, ignoring its blocks.
func (t *Task) ownCapture() (capture connection.Capture, set bool) {
	if t.Output == nil {
		return connection.Capture{}, false
	}
	return t.Output.Capture.Resolved()
}

// effectiveCapture returns the nearest explicit stdout policy, from the task or
// its enclosing blocks, and otherwise the bounded default.
func (t *Task) effectiveCapture() connection.Capture {
	if capture, set := t.ownCapture(); set {
		return capture
	}
	for s := t.scope; s != nil; s = s.parent {
		if capture, set := s.capture.Resolved(); set {
			return capture
		}
	}
	return connection.Capture{}
}

// sensitive reports whether the task or any enclosing block asks for its
// payloads to be withheld.
func (t *Task) sensitive() bool {
	if t.Output != nil && t.Output.Sensitive {
		return true
	}
	for s := t.scope; s != nil; s = s.parent {
		if s.sensitive {
			return true
		}
	}
	return false
}

// A scope holds the settings inherited by a role invocation, play section or nested
// block.
type scope struct {
	parent   *scope
	role     string
	defaults map[string]any
	tags     []string
	// Blocks can override inherited escalation and delegation.
	sudo       modules.SudoSetting
	delegateTo string
	// capture is a block's default stdout policy.
	capture modules.CaptureSetting
	// sensitive is a block's request to withhold its tasks' payloads.
	sensitive bool

	// Only tasks in a role invocation see its private handlers.
	roleHandlers Tasks
	playHandlers Tasks
}

// root returns the outermost scope in s's chain - the role or pre/post
// section a block, however deeply nested, ultimately belongs to - nil for
// a task with no scope at all.
func (s *scope) root() *scope {
	for s != nil && s.parent != nil {
		s = s.parent
	}
	return s
}

// effectiveDefaults returns the defaults for the enclosing invocation.
func (s *scope) effectiveDefaults() map[string]any {
	if s == nil {
		return nil
	}
	return s.root().defaults
}

// effectiveSudo returns the nearest explicit block setting.
func (s *scope) effectiveSudo() (user string, set bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if user, set := cur.sudo.Resolved(); set {
			return user, set
		}
	}
	return "", false
}

// effectiveDelegate returns the nearest explicit delegation target.
func (s *scope) effectiveDelegate() (name string, set bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if cur.delegateTo != "" {
			return cur.delegateTo, true
		}
	}
	return "", false
}

// subscribers returns matching role handlers before play handlers, preserving
// declaration order in each list.
func (s *scope) subscribers(name string) Tasks {
	if s == nil {
		return nil
	}
	root := s.root()
	return subscribers(root.roleHandlers, root.playHandlers, name)
}

func subscribers(roleHandlers, playHandlers Tasks, name string) Tasks {
	var out Tasks
	for _, list := range []Tasks{roleHandlers, playHandlers} {
		for _, h := range list {
			if h.With != nil && h.With.Subscribe == name {
				out = append(out, h)
			}
		}
	}
	return out
}

// Scoped binds defaults, tags and handlers without modifying the original task
// list.
func (ts Tasks) Scoped(role string, defaults map[string]any, tags []string, roleHandlers, playHandlers Tasks) Tasks {
	section := &scope{role: role, defaults: defaults, tags: tags, roleHandlers: roleHandlers, playHandlers: playHandlers}
	return ts.scopedTo(section)
}

// scopedTo propagates the section through nested blocks.
func (ts Tasks) scopedTo(section *scope) Tasks {
	out := make(Tasks, len(ts))
	for i, t := range ts {
		task := *t
		task.scope = section
		if task.Block != nil {
			block := *task.Block
			block.Tasks = block.Tasks.scopedTo(task.blockScope(section))
			task.Block = &block
		}
		out[i] = &task
	}
	return out
}

// blockScope builds the child scope a block's own tasks inherit through:
// parent is the scope enclosing the block itself, so tags, sudo and
// delegate_to still resolve outward from here for any descendant that
// leaves its own unset.
func (t *Task) blockScope(parent *scope) *scope {
	child := &scope{parent: parent}
	if t.Output != nil {
		child.capture = t.Output.Capture
		child.sensitive = t.Output.Sensitive
	}
	if t.With == nil {
		return child
	}
	child.tags = t.With.Tags
	child.sudo = t.With.Sudo
	child.delegateTo = t.With.DelegateTo
	return child
}
