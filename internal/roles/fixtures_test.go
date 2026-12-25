package roles

import (
	"os"
	"path/filepath"
	"testing"
)

// writeRole drops a minimal role.yml - no tasks or handlers - at
// <base>/<name>/role.yml.
func writeRole(t *testing.T, base, name string) {
	t.Helper()
	writeRoleFile(t, base, name, "name: "+name+"\ntasks: []\n")
}

// writeRoleFile drops a role.yml with arbitrary content, unlike writeRole
// which always writes the minimal fixture.
func writeRoleFile(t *testing.T, base, name, roleYAML string) {
	t.Helper()
	dir := filepath.Join(base, name)
	if err := os.MkdirAll(filepath.Join(dir, "tasks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "role.yml"), []byte(roleYAML), 0o644); err != nil {
		t.Fatal(err)
	}
}
