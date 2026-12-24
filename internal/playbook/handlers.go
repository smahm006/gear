package playbook

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/smahm006/gear/internal/tasks"
)

// HandlersFileError identifies the play and handler file that failed to load.
type HandlersFileError struct {
	Path string
	Err  error
}

func (e *HandlersFileError) Error() string {
	return fmt.Sprintf("loading handlers_files %q: %v", e.Path, e.Err)
}

func (e *HandlersFileError) Unwrap() error { return e.Err }

// loadHandlersFiles validates each import while its path is available.
func loadHandlersFiles(playbook_path string, files []string) (tasks.Tasks, error) {
	dir := filepath.Dir(playbook_path)
	var out tasks.Tasks
	for _, file := range files {
		if filepath.IsAbs(file) || strings.Contains(file, "{{") {
			return nil, &HandlersFileError{Path: file, Err: errors.New("expected a literal playbook-relative path")}
		}
		path := filepath.Join(dir, file)
		var list tasks.Tasks
		if err := list.Load(path, true, nil, nil); err != nil {
			return nil, &HandlersFileError{Path: path, Err: err}
		}
		out = append(out, list...)
	}
	return out, nil
}
