package playbook

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/inventory"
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

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	defer t.Chdir(cwd)

	vars, err := loadVarsFiles(filepath.Join(dir, "site.yml"), []string{"vars/common.yml", "vars/production.yml"})
	if err != nil {
		t.Fatalf("loadVarsFiles: %v", err)
	}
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

	vars, err := loadVarsFiles(filepath.Join(dir, "site.yml"), []string{"vars/production.yml", "vars/common.yml"})
	if err != nil {
		t.Fatalf("loadVarsFiles: %v", err)
	}
	if vars["port"] != 80 {
		t.Fatalf("port = %v, want 80 (common.yml loaded last)", vars["port"])
	}
}

func TestLoadVarsFilesMissingFile(t *testing.T) {
	dir := t.TempDir()
	_, err := loadVarsFiles(filepath.Join(dir, "site.yml"), []string{"vars/missing.yml"})
	var varsErr *VarsFileError
	if !errors.As(err, &varsErr) || varsErr.Path != filepath.Join(dir, "vars/missing.yml") {
		t.Fatalf("loadVarsFiles error = %v, want *VarsFileError naming the missing path", err)
	}
}

func TestLoadVarsFilesInvalidYAML(t *testing.T) {
	dir := t.TempDir()
	writePlaybookFile(t, dir, "vars/bad.yml", "key: [unterminated\n")
	_, err := loadVarsFiles(filepath.Join(dir, "site.yml"), []string{"vars/bad.yml"})
	var varsErr *VarsFileError
	if !errors.As(err, &varsErr) {
		t.Fatalf("loadVarsFiles error = %v, want *VarsFileError", err)
	}
}

func TestLoadVarsFilesNonMappingRoot(t *testing.T) {
	dir := t.TempDir()
	writePlaybookFile(t, dir, "vars/list.yml", "- one\n- two\n")
	_, err := loadVarsFiles(filepath.Join(dir, "site.yml"), []string{"vars/list.yml"})
	var varsErr *VarsFileError
	if !errors.As(err, &varsErr) {
		t.Fatalf("loadVarsFiles error = %v, want *VarsFileError for a non-mapping root", err)
	}
}

func TestLoadVarsFilesEmptyFileIsNotAMapping(t *testing.T) {
	dir := t.TempDir()
	writePlaybookFile(t, dir, "vars/empty.yml", "")
	_, err := loadVarsFiles(filepath.Join(dir, "site.yml"), []string{"vars/empty.yml"})
	var varsErr *VarsFileError
	if !errors.As(err, &varsErr) {
		t.Fatalf("loadVarsFiles error = %v, want *VarsFileError for an empty document", err)
	}
}

func TestLoadVarsFilesNoneRequested(t *testing.T) {
	vars, err := loadVarsFiles("/any/site.yml", nil)
	if err != nil {
		t.Fatalf("loadVarsFiles: %v", err)
	}
	if len(vars) != 0 {
		t.Fatalf("vars = %v, want empty", vars)
	}
}

// TestPlaybookLoadRejectsVarsFilesBeforeAnyPreTask proves a bad vars_files
// entry fails during Load, before Run ever dispatches a pre-task (D17).
func TestPlaybookLoadRejectsVarsFilesBeforeAnyPreTask(t *testing.T) {
	dir := t.TempDir()
	writePlaybookFile(t, dir, "site.yml", `- groups: [web]
  vars_files: [vars/missing.yml]
  pre: [!shell {name: greet, cmd: echo}]
`)
	inv := inventory.NewInventory()
	inv.Groups["web"] = inventory.NewGroup("web")
	flags := &cli.Flags{PlaybookPath: filepath.Join(dir, "site.yml")}

	var p Playbook
	err := p.Load(flags, &cli.Config{}, inv)
	var varsErr *VarsFileError
	if !errors.As(err, &varsErr) {
		t.Fatalf("Playbook.Load error = %v, want *VarsFileError", err)
	}
}

// TestPlaybookLoadVarsFilesFromAnotherWorkingDirectory proves vars_files
// resolve against the playbook's own directory, not the process cwd (D17).
func TestPlaybookLoadVarsFilesFromAnotherWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	writePlaybookFile(t, dir, "site.yml", `- groups: [web]
  vars_files: [vars/common.yml]
  pre: [!shell {name: greet, cmd: echo}]
`)
	writePlaybookFile(t, dir, "vars/common.yml", "port: 8080\n")
	inv := inventory.NewInventory()
	inv.Groups["web"] = inventory.NewGroup("web")
	flags := &cli.Flags{PlaybookPath: filepath.Join(dir, "site.yml")}

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	defer t.Chdir(cwd)

	var p Playbook
	if err := p.Load(flags, &cli.Config{}, inv); err != nil {
		t.Fatalf("Playbook.Load: %v", err)
	}
	if p[0].varsFiles["port"] != 8080 {
		t.Fatalf("varsFiles[port] = %v, want 8080", p[0].varsFiles["port"])
	}
}
