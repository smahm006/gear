// block.go implements !block (D8-D9): a group of child tasks under
// shared scope rather than a module of its own. A block never names a
// remote command or a module-specific query - the engine coordinates its
// children's barriers instead of dispatching it directly (TICKET-025 of
// M1-25 wires that execution; this file owns loading and scope only).

package tasks

import (
	"errors"
	"fmt"

	"github.com/smahm006/gear/internal/yamlx"
)

// ErrEmptyBlock reports a !block with no tasks at all (D8).
var ErrEmptyBlock = errors.New("block has no tasks")

// ErrBlockRetryNotAllowed reports and.retry or and.delay set directly on
// a block (D9) - a block never retries as a unit; its children may retry
// independently.
var ErrBlockRetryNotAllowed = errors.New("and.retry and and.delay are not allowed on a block")

// DuplicateBlockSaveError reports two direct children of a saved block
// sharing one save name (D16) - their results would collide under one
// key in the block's own aggregate results.
type DuplicateBlockSaveError struct {
	Save string
}

func (e *DuplicateBlockSaveError) Error() string {
	return fmt.Sprintf("duplicate save %q among this block's direct children", e.Save)
}

// Block is !block's own shape: a non-empty, recursively-parsed task list
// (D8) that declares no defaults of its own - its children inherit
// through the enclosing scope instead (D9).
type Block struct {
	Tasks Tasks `yaml:"tasks"`
}

// UnmarshalYAML decodes block's tasks list the same way any other task
// list loads - each entry recurses through Task.UnmarshalYAML, so a
// nested !block decodes exactly like a top-level one - and rejects an
// empty or omitted list (D8) before anything downstream has to.
func (b *Block) UnmarshalYAML(value *yamlx.Node) error {
	var fields struct {
		Tasks Tasks `yaml:"tasks"`
	}
	if err := yamlx.Decode(value, &fields); err != nil {
		return err
	}
	if len(fields.Tasks) == 0 {
		return ErrEmptyBlock
	}
	b.Tasks = fields.Tasks
	return nil
}

// validateBlockSaves checks D16's duplicate-save rule: it only matters
// once t itself has a save name, since only then do its direct
// children's results collide under one aggregate.
func validateBlockSaves(t *Task) error {
	if t.Save == "" {
		return nil
	}
	seen := make(map[string]bool, len(t.Block.Tasks))
	for _, child := range t.Block.Tasks {
		if child.Save == "" {
			continue
		}
		if seen[child.Save] {
			return &DuplicateBlockSaveError{Save: child.Save}
		}
		seen[child.Save] = true
	}
	return nil
}
