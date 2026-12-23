package tasks

import (
	"errors"
	"fmt"

	"github.com/smahm006/gear/internal/yamlx"
)

// ErrEmptyBlock reports a block without tasks.
var ErrEmptyBlock = errors.New("block has no tasks")

// ErrBlockRetryNotAllowed reports retry settings on a block. Only its children can
// retry.
var ErrBlockRetryNotAllowed = errors.New("and.retry and and.delay are not allowed on a block")

// DuplicateBlockSaveError reports conflicting child names in a saved block.
type DuplicateBlockSaveError struct {
	Save string
}

func (e *DuplicateBlockSaveError) Error() string {
	return fmt.Sprintf("duplicate save %q among this block's direct children", e.Save)
}

// Block contains a non-empty list of tasks, including nested blocks.
type Block struct {
	Tasks Tasks `yaml:"tasks"`
}

// UnmarshalYAML decodes the children using the ordinary task parser.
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

// validateBlockSaves ensures each saved child has a unique key in the aggregate.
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
