// Each --extra-vars argument supplies one string value. Splitting at the
// first equals sign preserves any others in the value. Later assignments
// to the same key win.

package playbook

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/smahm006/gear/internal/merge"
	"github.com/smahm006/gear/internal/yamlx"
)

// ExtraVarsError wraps a malformed --extra-vars entry.
type ExtraVarsError struct {
	Entry string
}

func (e *ExtraVarsError) Error() string {
	return fmt.Sprintf("invalid --extra-vars %q: want key=value", e.Entry)
}

// parseExtraVars turns --extra-vars' repeated "key=value" entries into a
// map. It is gear's strongest variable tier.
func parseExtraVars(entries []string) (map[string]interface{}, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	vars := make(map[string]interface{}, len(entries))
	for _, entry := range entries {
		key, value, found := strings.Cut(entry, "=")
		if !found || key == "" {
			return nil, &ExtraVarsError{Entry: entry}
		}
		vars[key] = value
	}
	return vars, nil
}

// VarsFileError wraps a problem loading or parsing one play vars_files
// entry, naming the resolved path so the file context survives (D17).
type VarsFileError struct {
	Path string
	Err  error
}

func (e *VarsFileError) Error() string {
	return fmt.Sprintf("loading vars_files %q: %v", e.Path, e.Err)
}

func (e *VarsFileError) Unwrap() error { return e.Err }

// loadVarsFiles reads play's vars_files entries in order, each an explicit,
// untemplated path relative to the playbook file's own directory regardless
// of the process's current working directory, and recursively merges them
// so a later file overrides an earlier one (D17-D18). Every file must
// exist, parse as valid YAML and decode to a mapping root; loadVarsFiles
// fails on the first problem, before anything in the play runs.
func loadVarsFiles(playbookPath string, files []string) (map[string]interface{}, error) {
	dir := filepath.Dir(playbookPath)
	vars := make(map[string]interface{})
	for _, file := range files {
		path := filepath.Join(dir, file)
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, &VarsFileError{Path: path, Err: err}
		}
		var m map[string]interface{}
		if err := yamlx.Unmarshal(path, data, &m); err != nil {
			return nil, &VarsFileError{Path: path, Err: err}
		}
		if m == nil {
			return nil, &VarsFileError{Path: path, Err: errors.New("must contain a mapping")}
		}
		vars = merge.Layer(vars, m)
	}
	return vars, nil
}
