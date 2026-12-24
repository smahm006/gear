package variables

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func writePlaybookFile(t *testing.T, dir, name, body string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadVarsFilesMergesInOrderRelativeToPlaybook(t *testing.T) {
	dir := t.TempDir()
	writePlaybookFile(t, dir, "vars/common.yml", "port: 80\nname: common\n")
	writePlaybookFile(t, dir, "vars/production.yml", "port: 443\n")

	t.Chdir(t.TempDir())

	files, err := LoadFiles(filepath.Join(dir, "site.yml"), []string{"vars/common.yml", "vars/production.yml"})
	if err != nil {
		t.Fatalf("LoadFiles: %v", err)
	}
	vars := Sources{Files: files}.Resolve(HostInput{Name: "web01"}, nil).Values
	if vars["port"] != 443 {
		t.Fatalf("port = %v, want 443 (later file wins)", vars["port"])
	}
	if vars["name"] != "common" {
		t.Fatalf("name = %v, want %q (earlier file's sibling key survives)", vars["name"], "common")
	}
}

func TestLoadVarsFilesReversedOrderFlipsWinner(t *testing.T) {
	dir := t.TempDir()
	writePlaybookFile(t, dir, "vars/common.yml", "port: 80\n")
	writePlaybookFile(t, dir, "vars/production.yml", "port: 443\n")

	files, err := LoadFiles(filepath.Join(dir, "site.yml"), []string{"vars/production.yml", "vars/common.yml"})
	if err != nil {
		t.Fatalf("LoadFiles: %v", err)
	}
	vars := Sources{Files: files}.Resolve(HostInput{Name: "web01"}, nil).Values
	if vars["port"] != 80 {
		t.Fatalf("port = %v, want 80 (common.yml loaded last)", vars["port"])
	}
}

func TestLoadVarsFilesMissingFile(t *testing.T) {
	dir := t.TempDir()
	_, err := LoadFiles(filepath.Join(dir, "site.yml"), []string{"vars/missing.yml"})
	var vars_err *VarsFileError
	if !errors.As(err, &vars_err) || vars_err.Path != filepath.Join(dir, "vars/missing.yml") {
		t.Fatalf("LoadFiles error = %v, want *VarsFileError naming the missing path", err)
	}
}

func TestLoadVarsFilesInvalidYAML(t *testing.T) {
	dir := t.TempDir()
	writePlaybookFile(t, dir, "vars/bad.yml", "key: [unterminated\n")
	_, err := LoadFiles(filepath.Join(dir, "site.yml"), []string{"vars/bad.yml"})
	var vars_err *VarsFileError
	if !errors.As(err, &vars_err) {
		t.Fatalf("LoadFiles error = %v, want *VarsFileError", err)
	}
}

func TestLoadVarsFilesNonMappingRoot(t *testing.T) {
	dir := t.TempDir()
	writePlaybookFile(t, dir, "vars/list.yml", "- one\n- two\n")
	_, err := LoadFiles(filepath.Join(dir, "site.yml"), []string{"vars/list.yml"})
	var vars_err *VarsFileError
	if !errors.As(err, &vars_err) {
		t.Fatalf("LoadFiles error = %v, want *VarsFileError for a non-mapping root", err)
	}
}

func TestLoadVarsFilesEmptyFileIsNotAMapping(t *testing.T) {
	dir := t.TempDir()
	writePlaybookFile(t, dir, "vars/empty.yml", "")
	_, err := LoadFiles(filepath.Join(dir, "site.yml"), []string{"vars/empty.yml"})
	var vars_err *VarsFileError
	if !errors.As(err, &vars_err) {
		t.Fatalf("LoadFiles error = %v, want *VarsFileError for an empty document", err)
	}
}

func TestLoadVarsFilesNoneRequested(t *testing.T) {
	files, err := LoadFiles("/any/site.yml", nil)
	if err != nil {
		t.Fatalf("LoadFiles: %v", err)
	}
	vars := Sources{Files: files}.Resolve(HostInput{Name: "web01"}, nil).Values
	if len(vars) != 0 {
		t.Fatalf("vars = %v, want empty", vars)
	}
}

func TestVarsFilesRequireLiteralRelativePaths(t *testing.T) {
	dir := t.TempDir()
	writePlaybookFile(t, dir, "{{ .file }}", "valid: true")
	writePlaybookFile(t, dir, "absolute.yml", "valid: true")
	for _, path := range []string{"{{ .file }}", filepath.Join(dir, "absolute.yml")} {
		_, err := LoadFiles(filepath.Join(dir, "site.yml"), []string{path})
		var file_err *VarsFileError
		if !errors.As(err, &file_err) || file_err.Path != path {
			t.Errorf("LoadFiles(%q) error = %v, want VarsFileError naming the path", path, err)
		}
	}
}

func TestParseExtra(t *testing.T) {
	got, err := ParseExtra([]string{"token=first", "token=a=b"})
	if err != nil || got["token"] != "a=b" {
		t.Fatalf("ParseExtra() = (%v, %v), want token a=b and no error", got, err)
	}
	for _, entry := range []string{"missing", "=empty"} {
		_, err := ParseExtra([]string{entry})
		var invalid *ExtraVarsError
		if !errors.As(err, &invalid) || invalid.Entry != entry {
			t.Errorf("ParseExtra(%q) error = %v, want ExtraVarsError for entry", entry, err)
		}
	}
}
