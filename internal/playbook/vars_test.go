package playbook

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/variables"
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
	var vars_err *variables.VarsFileError
	if !errors.As(err, &vars_err) {
		t.Fatalf("Playbook.Load error = %v, want *variables.VarsFileError", err)
	}
}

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

	t.Chdir(t.TempDir())

	var p Playbook
	if err := p.Load(flags, &cli.Config{}, inv); err != nil {
		t.Fatalf("Playbook.Load: %v", err)
	}
	if p[0].variableFiles[0].Values["port"] != 8080 {
		t.Fatalf("vars_files[port] = %v, want 8080", p[0].variableFiles[0].Values["port"])
	}
}

func TestVarsFilesResetWeakerMappings(t *testing.T) {
	dir := t.TempDir()
	writePlaybookFile(t, dir, "first.yml", "config: null\n")
	writePlaybookFile(t, dir, "second.yml", "config: {port: 42}\n")
	writePlaybookFile(t, dir, "site.yml", `
- groups: [ga]
  defaults: {config: {old: true}}
  vars_files: [first.yml, second.yml]
  pre:
    - !shell {name: probe, cmd: 'printf "%s" "{{ .config.port }}/{{ defined "config.old" }}/{{ defined "config.host" }}"', save: probe}
`)
	rs := buildThreeHostRunState(t, filepath.Join(dir, "site.yml"), nil)
	rs.Inventory.Hosts["a"].Variables["config"] = map[string]any{"host": true}
	var p Playbook
	if err := p.Load(rs.ParsedFlags, &cli.Config{}, rs.Inventory); err != nil {
		t.Fatal(err)
	}
	if err := p.Run(t.Context(), rs); err != nil {
		t.Fatal(err)
	}
	if got := rs.Runtime["a"]["probe"].(map[string]any)["out"]; got != "42/false/false" {
		t.Errorf("probe.out = %v, want 42/false/false", got)
	}
}
