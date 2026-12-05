package webui

import (
	"io/fs"
	"strings"
	"testing"
)

func TestEmbeddedFrontendPresent(t *testing.T) {
	root := FS()
	index, err := fs.ReadFile(root, "index.html")
	if err != nil {
		t.Fatalf("read embedded index.html: %v", err)
	}
	if !strings.Contains(string(index), `<div id="app">`) {
		t.Fatalf("embedded index.html looks like a placeholder")
	}

	workers, err := fs.Glob(root, "assets/brythonWorker-*.js")
	if err != nil || len(workers) != 1 {
		t.Fatalf("expected one embedded Brython worker, got %v: %v", workers, err)
	}

	entries, err := fs.ReadDir(root, "assets")
	if err != nil || len(entries) == 0 {
		t.Fatalf("embedded assets directory missing or empty: %v", err)
	}
}
