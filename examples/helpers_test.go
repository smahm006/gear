package examples_test

import (
	"os"
	"testing"
)

func checkFreeSpace(t *testing.T, name string, runtime map[string]any, preview bool) {
	t.Helper()
	free_space, _ := runtime["free_space"].(map[string]any)
	if preview {
		if free_space["skip_reason"] != "check_mode" || free_space["out"] != nil || free_space["rc"] != nil || free_space["err"] != nil {
			t.Errorf("%s: free_space = %#v, want a skip without command results", name, free_space)
		}
	} else if free_space["out"] != "20000\n" || free_space["rc"] != 0 {
		t.Errorf("%s: free_space = %#v, want 20000 and exit 0", name, free_space)
	}
}

func checkApplicationTree(t *testing.T, name, config string, want_mode os.FileMode) {
	t.Helper()
	if want_mode == 0 {
		assertAbsent(t, "app")
		return
	}
	for _, path := range []string{"app", "app/config", "app/data", "app/logs"} {
		if info, err := os.Stat(path); err != nil || !info.IsDir() {
			t.Errorf("%s: stat %s = %v, want a directory", name, path, err)
		}
	}
	info, err := os.Stat(config)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if got := info.Mode(); got != want_mode {
		t.Errorf("%s: %s mode = %o, want %o", name, config, got, want_mode)
	}
}

func assertAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("stat %s = %v, want absent", path, err)
	}
}
