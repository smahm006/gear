// A YAML tag such as !shell selects the module that decodes the task's
// parameters. The tags used by --tags are separate selection metadata.

package tasks

import (
	"fmt"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/yamlx"
)

func decodeModule(value *yamlx.Node) (engine.Module, error) {
	var m engine.Module
	switch tag := yamlx.NodeTag(value); tag {
	case "shell":
		m = &modules.Shell{}
	case "set":
		m = &modules.Set{}
	case "facts":
		m = &modules.Facts{}
	case "echo":
		m = &modules.Echo{}
	case "debug":
		m = &modules.Debug{}
	case "fail":
		m = &modules.Fail{}
	case "assert":
		m = &modules.Assert{}
	default:
		return nil, fmt.Errorf("unknown module %q", tag)
	}
	if err := yamlx.Decode(value, m); err != nil {
		return nil, err
	}
	return m, nil
}
