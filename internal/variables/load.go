package variables

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/smahm006/gear/internal/yamlx"
)

// ParseExtra turns --extra-vars' repeated "key=value" entries into a
// map. It is gear's strongest variable tier.
func ParseExtra(entries []string) (map[string]interface{}, error) {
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

// LoadFiles validates imports before execution and keeps each layer
// separate so null and scalar replacements take effect in file order.
func LoadFiles(playbook_path string, files []string) ([]File, error) {
	dir := filepath.Dir(playbook_path)
	var vars []File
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
		vars = append(vars, File{Path: path, Values: m})
	}
	return vars, nil
}
