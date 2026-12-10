package local

import (
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
	"testing"

	"netease-music-mygo/internal/native"
)

// Run the existing format and lyric fixtures through the same optional bundle
// as the app. With no resources configured they exercise the Go reader.
func TestMain(m *testing.M) {
	if dir := os.Getenv("CLOUDY_TEST_LIBRARY_RESOURCES"); dir != "" {
		h, err := native.OpenLibrary(dir, "libcloudy_library.dylib")
		if err != nil {
			panic(err)
		}
		if !RegisterNativeTags(h) || !RegisterNativeLyricSources(h) {
			panic("bundled library missing tag or lyric reader")
		}
	}
	os.Exit(m.Run())
}

// Repeated frames beyond a small native output buffer must still reach the last tag.
func TestLibraryTagOverflow(t *testing.T) {
	var frames [][]byte
	for range 40 {
		frames = append(frames, id3Frame("TPE1", []byte{3, 'a'}))
	}
	frames = append(frames, id3Frame("TIT2", []byte{3, 'z'}))
	var s Song
	readID3v2(mp3With(frames...), &s)
	if s.Title != "z" || s.Artist != "a" {
		t.Fatalf("%+v", s)
	}
}

// The real reader must reach the native ID3, FLAC and MP4 extractors through Read.
// Keep the expected metadata independent of which backend is installed.
func TestLibraryTagReaders(t *testing.T) {
	real := tagReader.Load()
	if real == 0 {
		t.Skip("set CLOUDY_TEST_LIBRARY_RESOURCES to the bundled library")
	}
	var accepted atomic.Uint32
	probe := purego.NewCallback(func(mode uintptr, data *byte, length uintptr, fields *tagField, capacity uintptr) uintptr {
		count, _, _ := purego.SyscallN(real, mode, uintptr(unsafe.Pointer(data)), length, uintptr(unsafe.Pointer(fields)), capacity)
		if count > 0 && count <= capacity && mode < 32 {
			accepted.Or(1 << mode)
		}
		return count
	})
	defer tagReader.Store(real)
	dir := t.TempDir()
	files := []string{filepath.Join(dir, "track.mp3"), filepath.Join(dir, "track.flac"), filepath.Join("testdata", "tagged.m4a")}
	writeFile(t, files[0], taggedMP3(t))
	writeFile(t, files[1], taggedFLAC())
	for _, path := range files {
		tagReader.Store(0)
		reference, err := Read(path)
		if err != nil {
			t.Fatal(err)
		}
		tagReader.Store(probe)
		got, err := Read(path)
		if err != nil || !reflect.DeepEqual(got, reference) {
			t.Fatalf("%s got %+v, %v; want %+v", path, got, err, reference)
		}
	}
	const expected = 1<<3 | 1<<tagVorbis | 1<<tagFLACPicture | 1<<tagITunes
	if seen := accepted.Load(); seen&expected != expected {
		t.Fatalf("processed tag blocks %#x, want %#x", seen, expected)
	}
}
