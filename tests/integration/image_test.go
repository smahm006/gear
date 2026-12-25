//go:build integration

package integration_test

import (
	"archive/tar"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// Docker export flattens the filesystem and hides keys deleted in later
// layers. Index the saved archive on disk so the manifest can come last.
func TestImageHasNoPrivateKey(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "image.tar")

	if _, err := docker("save", "-o", archive, loadSuiteEnv(t).Image); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	entries := make(map[string]*io.SectionReader)
	tr := tar.NewReader(file)
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		offset, err := file.Seek(0, io.SeekCurrent)
		if err != nil {
			t.Fatal(err)
		}
		entries[header.Name] = io.NewSectionReader(file, offset, header.Size)
	}

	manifest := entries["manifest.json"]
	if manifest == nil {
		t.Fatal("missing Docker image manifest")
	}
	var images []struct{ Layers []string }
	if err := json.NewDecoder(manifest).Decode(&images); err != nil {
		t.Fatal(err)
	}
	if len(images) != 1 || len(images[0].Layers) == 0 {
		t.Fatalf("manifest = %v, want one image with layers", images)
	}
	for _, name := range images[0].Layers {
		layer := entries[name]
		if layer == nil {
			t.Fatalf("missing image layer %q", name)
		}
		checkLayer(t, name, layer)
	}
}
