package app

import (
	"os"
	"sync/atomic"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
)

func restoreLibrarySymbolsAfterTest(t *testing.T) {
	t.Helper()
	match := nativeLibraryMatch.Load()
	sort := nativeLibrarySort.Load()
	paths := nativeLibraryScanPaths.Load()
	reuse := nativeLibraryScanReuse.Load()
	t.Cleanup(func() {
		nativeLibraryMatch.Store(match)
		nativeLibrarySort.Store(sort)
		nativeLibraryScanPaths.Store(paths)
		nativeLibraryScanReuse.Store(reuse)
	})
}

// A large overlapping scan reaches both Rust operations and gives the same catalog if either declines or is missing.
func TestRustLibraryScanIncremental(t *testing.T) {
	resources := os.Getenv("CLOUDY_TEST_LIBRARY_RESOURCES")
	if resources == "" {
		t.Skip("set CLOUDY_TEST_LIBRARY_RESOURCES to the Rust library resources")
	}
	restoreLibrarySymbolsAfterTest(t)
	if err := loadNativeLibrary(resources); err != nil {
		t.Fatal(err)
	}
	paths, reuse := nativeLibraryScanPaths.Load(), nativeLibraryScanReuse.Load()
	if paths == 0 || reuse == 0 {
		t.Fatal("bundled library is missing scan symbols")
	}

	var pathCalls, reuseCalls atomic.Int64
	probePaths := purego.NewCallback(func(ends *uintptr, old, found uintptr, keys *byte, size uintptr, out *int) uint32 {
		status, _, _ := purego.SyscallN(paths, uintptr(unsafe.Pointer(ends)), old, found, uintptr(unsafe.Pointer(keys)), size, uintptr(unsafe.Pointer(out)))
		if uint32(status) == 1 {
			pathCalls.Add(1)
		}
		return uint32(status)
	})
	probeReuse := purego.NewCallback(func(rows *byte, count uintptr, out *byte) uint32 {
		status, _, _ := purego.SyscallN(reuse, uintptr(unsafe.Pointer(rows)), count, uintptr(unsafe.Pointer(out)))
		if uint32(status) == 1 {
			reuseCalls.Add(1)
		}
		return uint32(status)
	})
	nativeLibraryScanPaths.Store(probePaths)
	nativeLibraryScanReuse.Store(probeReuse)
	check := libraryRescanFixture(t, 273)
	check(t)
	if pathCalls.Load() == 0 || reuseCalls.Load() == 0 {
		t.Fatalf("accepted native path plans %d, reuse batches %d", pathCalls.Load(), reuseCalls.Load())
	}

	// Each optional symbol can be missing or reject a batch without losing a song.
	rejectPaths := purego.NewCallback(func(_ *uintptr, _, _ uintptr, _ *byte, _ uintptr, _ *int) uint32 { return 0 })
	rejectReuse := purego.NewCallback(func(_ *byte, _ uintptr, _ *byte) uint32 { return 0 })
	for _, tc := range []struct {
		name         string
		paths, reuse uintptr
	}{
		{"missing paths", 0, reuse},
		{"missing reuse", paths, 0},
		{"rejected plans", rejectPaths, rejectReuse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nativeLibraryScanPaths.Store(tc.paths)
			nativeLibraryScanReuse.Store(tc.reuse)
			check(t)
		})
	}
}
