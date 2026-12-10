package player

import (
	"os"
	"testing"

	"github.com/ebitengine/purego"

	"netease-music-mygo/internal/local"
	"netease-music-mygo/internal/native"
)

// The packaged local matcher serves playback and export with all sources present and as each goes away.
func TestRustLibraryLyricSourcePriority(t *testing.T) {
	dir := os.Getenv("CLOUDY_TEST_LIBRARY_RESOURCES")
	if dir == "" {
		t.Skip("set CLOUDY_TEST_LIBRARY_RESOURCES to the Rust library resources")
	}
	h, err := native.OpenLibrary(dir, "libcloudy_library.dylib")
	if err != nil {
		t.Fatal(err)
	}
	defer purego.Dlclose(h)
	if !local.RegisterNativeLyricSources(h) {
		t.Fatal("bundled library is missing lyric operations")
	}
	defer local.RegisterNativeLyricSources(0)
	checkLibraryLyricSourcePriority(t)
}
