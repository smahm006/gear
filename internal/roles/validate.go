// Role lookup tries configured directories before the playbook's own roles
// directory. The first matching role.yml determines where the loader looks
// for that role's task and handler files.

package roles

import (
	"fmt"
	"os"
	"path/filepath"
)

type ValidationError struct {
	Name string
	Err  error
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("validating role %q:\n%v", e.Name, e.Err)
}

func (e *ValidationError) Unwrap() error { return e.Err }

// SearchPath builds a role search path in priority order: configured
// (--roles, then GEAR_ROLES_PATH - cli.Config has already resolved that
// pair), then roles/ beside the playbook.
func SearchPath(configured []string, playbookPath string) []string {
	path := make([]string, 0, len(configured)+1)
	path = append(path, configured...)
	path = append(path, filepath.Join(filepath.Dir(playbookPath), "roles"))
	return path
}

// findRole locates the role named name by trying each directory in
// searchPath in order and returning the first one holding a role.yml,
// along with that file's contents. Every role must have a role.yml.
func findRole(name string, searchPath []string) (dir string, definition []byte, err error) {
	for _, base := range searchPath {
		dir := filepath.Join(base, name)
		data, err := os.ReadFile(filepath.Join(dir, "role.yml"))
		if err != nil {
			continue
		}
		return dir, data, nil
	}
	return "", nil, &ValidationError{
		Name: name,
		Err:  fmt.Errorf("role.yml not found in any of %v", searchPath),
	}
}
