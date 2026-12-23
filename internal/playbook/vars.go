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

	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/tasks"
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

// loadVarsFiles validates imports before execution and keeps each layer
// separate so null and scalar replacements take effect in file order.
func loadVarsFiles(playbook_path string, files []string) ([]inventory.VarsFile, error) {
	dir := filepath.Dir(playbook_path)
	var vars []inventory.VarsFile
	for _, file := range files {
		path := filepath.Join(dir, file)
		if filepath.IsAbs(file) || strings.Contains(file, "{{") {
			return nil, &VarsFileError{Path: file, Err: errors.New("expected a literal playbook-relative path")}
		}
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
		vars = append(vars, inventory.VarsFile{Path: path, Values: m})
	}
	return vars, nil
}

// HandlersFileError wraps a problem loading one play handlers_files
// entry, naming the resolved path (D4).
type HandlersFileError struct {
	Path string
	Err  error
}

func (e *HandlersFileError) Error() string {
	return fmt.Sprintf("loading handlers_files %q: %v", e.Path, e.Err)
}

func (e *HandlersFileError) Unwrap() error { return e.Err }

// loadHandlersFiles loads every play handlers_files entry in order (D4),
// each one an ordinary handlers list - Tasks.Load validates it once
// loaded, not here, since the whole play's handlers (these files plus any
// inline ones) validate together as one list.
func loadHandlersFiles(playbook_path string, files []string) (tasks.Tasks, error) {
	dir := filepath.Dir(playbook_path)
	var out tasks.Tasks
	for _, file := range files {
		if filepath.IsAbs(file) || strings.Contains(file, "{{") {
			return nil, &HandlersFileError{Path: file, Err: errors.New("expected a literal playbook-relative path")}
		}
		path := filepath.Join(dir, file)
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, &HandlersFileError{Path: path, Err: err}
		}
		var list tasks.Tasks
		if err := yamlx.Unmarshal(path, data, &list); err != nil {
			return nil, &HandlersFileError{Path: path, Err: err}
		}
		out = append(out, list...)
	}
	return out, nil
}
