// Package native locates the optional Rust libraries shipped in macOS builds.
package native

import (
	"os"
	"path/filepath"
	"runtime"

	"github.com/ebitengine/purego"
)

// OpenLibrary uses the flat bundle resources or the architecture-specific
// directory staged by the local build. The caller owns the returned handle.
func OpenLibrary(resources, filename string) (uintptr, error) {
	path := filepath.Join(resources, filename)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		path = filepath.Join(resources, "darwin-"+runtime.GOARCH, filename)
	}
	return purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
}
