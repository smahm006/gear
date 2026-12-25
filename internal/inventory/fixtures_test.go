package inventory

import (
	"os"
	"path/filepath"
	"testing"
)

func writeInventory(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "inventory.yml")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatalf("writeInventory: %v", err)
	}
	return path
}
