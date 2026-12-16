package core

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestP7BPlatformBoundary guards the new Core packages against leaking
// browser-only or platform-specific implementation dependencies. Legacy
// adapter trees (wasm/*, internal/*_js.go, pkg/db/db_js.go) remain isolated
// behind build tags and are intentionally not imported by Core.
func TestP7BPlatformBoundary(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve repo path")
	}
	repo := filepath.Dir(filepath.Dir(file))
	dirs := []string{"core", "event", "transport", "storage", "storage/sqlite", "client"}
	forbiddenExact := map[string]bool{
		"syscall/js": true,
		"C":          true,
		"os/exec":    true,
	}
	for _, rel := range dirs {
		dir := filepath.Join(repo, filepath.FromSlash(rel))
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			path := filepath.Join(dir, name)
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read %s: %v", path, err)
			}
			if rel == "storage/sqlite" && !strings.Contains(string(src), "//go:build !js") {
				t.Errorf("%s must stay excluded from js/wasm builds", filepath.Join(rel, name))
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, src, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("parse %s: %v", path, err)
			}
			for _, imp := range f.Imports {
				p := strings.Trim(imp.Path.Value, `"`)
				if forbiddenExact[p] || strings.HasPrefix(p, "aim/aim-sdk-core/wasm") {
					t.Errorf("%s directly imports platform-specific package %q", filepath.Join(rel, name), p)
				}
			}
		}
	}
}
