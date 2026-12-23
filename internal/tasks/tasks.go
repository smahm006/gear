// Package tasks decodes tagged YAML tasks and prepares them for the engine.
// It separates shared modifiers from module parameters and binds role
// defaults and tags to each invocation.
package tasks

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/templar"
	"github.com/smahm006/gear/internal/yamlx"
)

// ErrMissingModuleTag reports a task value with no module tag at all - a
// plain mapping or scalar never names which module to run (D20). Distinct
// from decodeModule's "unknown module" error, which does have a tag, just
// not one gear recognises.
var ErrMissingModuleTag = errors.New("task has no module tag, e.g. !shell")

// hasModuleTag reports whether tag names an explicit module, as opposed to
// a node's default resolved tag ("!!map", "!!str", "!!null", ...), which
// the YAML library always prefixes with "!!".
func hasModuleTag(tag string) bool {
	return tag != "" && !strings.HasPrefix(tag, "!!")
}

// normalizeTaskNode accepts a task's raw node in the two shapes D20
// requires: an ordinary mapping, or a genuinely bare tagged scalar such as
// "!facts" or "!facts {}" with nothing else on the line. Both forms must
// carry an explicit module tag; everything else - an untagged mapping, an
// arbitrary scalar, a sequence - is rejected here, before splitTaskNode
// ever runs, so the resulting diagnostic names the actual problem instead
// of an incidental strict-decode failure further down.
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
	scope  *scope
	Name   string `yaml:"name"`
	Module engine.Module
	// Block is !block's own nested task list (D8) - nil for an ordinary
	// task. A block has neither a Module nor a remote command of its
	// own, so the two fields are mutually exclusive.
	Block *Block
	With  *modules.With `yaml:"with"`
	And   *modules.And  `yaml:"and"`
	// Save is D1's task-level save keyword - the host variable name this
	// task's result is bound under once it finalises. A module never owns
	// this itself.
	Save string `yaml:"save"`
	// Report is report.changed/report.failed (D12), universal across every
	// module rather than owned by shell alone.
	Report *Report `yaml:"report"`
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
		case "name", "with", "and", "save", "report":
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
		Name   string        `yaml:"name"`
		With   *modules.With `yaml:"with"`
		And    *modules.And  `yaml:"and"`
		Save   string        `yaml:"save"`
		Report *Report       `yaml:"report"`
	}
	if err := yamlx.Decode(taskNode, &fields); err != nil {
		return err
	}
	t.Name = fields.Name
	t.With = fields.With
	t.And = fields.And
	if fields.Save == "item" || strings.HasPrefix(fields.Save, "gear_") {
		return &ValidationError{Name: fields.Name, Err: fmt.Errorf("save name %q is reserved", fields.Save)}
	}
	t.Save = fields.Save
	t.Report = fields.Report
	if t.With != nil && t.With.Condition != "" {
		condition, err := templar.ParseCondition(t.With.Condition)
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

// Load reads path as a task list and validates it against gear's
// handler rules (D3-D5): handlers is true for a handlers list - a role's
// handlers/ file, or the play's own handlers_files - false for
// everything else (pre, post, a role's own tasks/ files). roleHandlers
// and playHandlers name the handler lists visible to this list's own
// and.notify; both are ignored when handlers is true.
func (t *Tasks) Load(path string, handlers bool, roleHandlers, playHandlers Tasks) error {
	yaml_data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := yamlx.Unmarshal(path, yaml_data, t); err != nil {
		return err
	}
	return Validate(*t, handlers, roleHandlers, playHandlers)
}

// A scope belongs to one role invocation, one pre/post section, or one
// block nested inside either. Hosts can advance through scopes
// independently. A block scope's parent is the scope lexically enclosing
// it - the role (or outer block) it is nested in - so tags, sudo and
// delegate_to inherit through arbitrarily deep nesting while role and
// defaults, which a block never declares itself, resolve from the
// nearest ancestor that does (D9, D11).
type scope struct {
	parent   *scope
	role     string
	defaults map[string]any
	tags     []string
	// sudo and delegateTo are this scope's own explicit with.sudo /
	// with.delegate_to, set only for a block scope - a role or pre/post
	// section never carries either itself (D11 ranks the play tier
	// separately, outside any scope).
	sudo        modules.SudoSetting
	delegateTo  string
	delegateSet bool
	// roleHandlers and playHandlers are the handler lists visible to
	// and.notify from this section (D3): set only on a root scope - a
	// role invocation's own private handlers, nil for pre/post, and the
	// whole play's handlers, set on every root. A block's own scope
	// never sets either itself; subscribers always resolves through
	// root().
	roleHandlers Tasks
	playHandlers Tasks
}

// root returns the outermost scope in s's chain - the role or pre/post
// section a block, however deeply nested, ultimately belongs to.
func (s *scope) root() *scope {
	for s.parent != nil {
		s = s.parent
	}
	return s
}

// effectiveRole resolves the nearest ancestor's role name - always the
// root's, since only a role or pre/post section ever sets it.
func (s *scope) effectiveRole() string {
	if s == nil {
		return ""
	}
	return s.root().role
}

// effectiveDefaults resolves the nearest ancestor's role defaults - again
// always the root's, for the same reason as effectiveRole.
func (s *scope) effectiveDefaults() map[string]any {
	if s == nil {
		return nil
	}
	return s.root().defaults
}

// effectiveSudo walks from s outward, innermost block first, reporting
// the nearest explicit with.sudo (D11). set is false when no scope in
// the chain declared one, so the caller falls through to the next
// precedence tier.
func (s *scope) effectiveSudo() (user string, set bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if user, set := cur.sudo.Resolved(); set {
			return user, set
		}
	}
	return "", false
}

// effectiveDelegate walks from s outward, innermost block first,
// reporting the nearest explicit with.delegate_to (D9, D10).
func (s *scope) effectiveDelegate() (name string, set bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if cur.delegateSet {
			return cur.delegateTo, true
		}
	}
	return "", false
}

// subscribers returns every handler visible to s matching name, role
// handlers first then play handlers, each in declaration order (D3,
// implementation defaults) - nil for a task with no scope at all.
func (s *scope) subscribers(name string) Tasks {
	if s == nil {
		return nil
	}
	root := s.root()
	var out Tasks
	for _, list := range []Tasks{root.roleHandlers, root.playHandlers} {
		for _, h := range list {
			if h.With != nil && h.With.Subscribe == name {
				out = append(out, h)
			}
		}
	}
	return out
}

// Scoped binds a task list to its defaults, role-level tags and visible
// handlers without mutating the parsed tasks, recursing into any nested
// block so its own children inherit through a child scope instead (D9).
// roleHandlers is this invocation's own private handlers (D3) - nil for
// pre/post, since a section outside any role has none of its own.
// playHandlers is the whole play's handlers, visible everywhere.
func (ts Tasks) Scoped(role string, defaults map[string]any, tags []string, roleHandlers, playHandlers Tasks) Tasks {
	section := &scope{role: role, defaults: defaults, tags: tags, roleHandlers: roleHandlers, playHandlers: playHandlers}
	return ts.scopedTo(section)
}

// scopedTo assigns section to every task in ts, recursing into a block's
// own children under a fresh child scope that carries only what that
// block itself declares - its own tags, sudo and delegate_to - with
// section as its parent (D9).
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
	if t.With == nil {
		return child
	}
	child.tags = t.With.Tags
	child.sudo = t.With.Sudo
	if t.With.DelegateTo != "" {
		child.delegateTo = t.With.DelegateTo
		child.delegateSet = true
	}
	return child
}
