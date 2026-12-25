package variables

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestLoadFiles(t *testing.T) {
	t.Run("merges in listed order", func(t *testing.T) {
		dir := t.TempDir()
		writePlaybookFile(t, dir, "vars/z-common.yml", "port: 80\nname: common\n")
		writePlaybookFile(t, dir, "vars/a-production.yml", "port: 443\n")
		t.Chdir(t.TempDir())

		files, err := LoadFiles(filepath.Join(dir, "site.yml"), []string{"vars/z-common.yml", "vars/a-production.yml"})

		if err != nil {
			t.Fatalf("LoadFiles: %v", err)
		}
		vars := Sources{Files: files}.Resolve(HostInput{Name: "web01"}, nil).Values
		if vars["port"] != 443 {
			t.Errorf("port = %v, want 443 (later file wins)", vars["port"])
		}
		if vars["name"] != "common" {
			t.Errorf("name = %v, want %q (earlier file's sibling key survives)", vars["name"], "common")
		}
	})
}

func TestLoadFilesRejectsInvalidInput(t *testing.T) {
	for _, tt := range []struct {
		name, file, body          string
		absent, absolute, literal bool
	}{
		{name: "missing", file: "vars/missing.yml", absent: true},
		{name: "list root", file: "vars/list.yml", body: "- one\n- two\n"},
		{name: "empty", file: "vars/empty.yml"},
		{name: "template path", file: "{{ .file }}", body: "valid: true", literal: true},
		{name: "absolute path", file: "absolute.yml", body: "valid: true", absolute: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if !tt.absent {
				writePlaybookFile(t, dir, tt.file, tt.body)
			}
			listed := tt.file
			if tt.absolute {
				listed = filepath.Join(dir, tt.file)
			}
			want := filepath.Join(dir, tt.file)
			if tt.literal {
				want = listed
			}

			_, err := LoadFiles(filepath.Join(dir, "site.yml"), []string{listed})

			var file_err *VarsFileError
			if !errors.As(err, &file_err) || file_err.Path != want {
				t.Errorf("LoadFiles(%q) error = %v, want VarsFileError naming %q", listed, err, want)
			}
		})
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

func TestParseExtra(t *testing.T) {
	t.Run("last value wins", func(t *testing.T) {
		entries := []string{"token=first", "token=a=b"}

		got, err := ParseExtra(entries)

		if err != nil || got["token"] != "a=b" {
			t.Fatalf("ParseExtra(%q) = (%v, %v), want token a=b and no error", entries, got, err)
		}
	})
	for _, tt := range []struct{ name, entry string }{
		{name: "no separator", entry: "missing"},
		{name: "no key", entry: "=empty"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			entries := []string{tt.entry}

			_, err := ParseExtra(entries)

			var invalid *ExtraVarsError
			if !errors.As(err, &invalid) || invalid.Entry != tt.entry {
				t.Errorf("ParseExtra(%q) error = %v, want ExtraVarsError for entry", tt.entry, err)
			}
		})
	}
}
