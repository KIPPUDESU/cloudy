package app

import (
	"bytes"
	"math"
	"os"
	"slices"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// A local catalog and its playback rows use the real permutation once, even when raw paths or timestamps tie.
func TestRustLibrarySortCatalog(t *testing.T) {
	resources := os.Getenv("CLOUDY_TEST_LIBRARY_RESOURCES")
	if resources == "" {
		t.Skip("set CLOUDY_TEST_LIBRARY_RESOURCES to the Rust library resources")
	}
	previous := nativeLibrarySort.Swap(0)
	t.Cleanup(func() { nativeLibrarySort.Store(previous) })
	if err := loadNativeLibrarySort(resources); err != nil {
		t.Fatal(err)
	}
	realSort := nativeLibrarySort.Load()
	if realSort == 0 {
		t.Fatal("missing library sort symbol")
	}
	const prefix = "sort-fixture/"
	var calls atomic.Int64
	var declined atomic.Bool
	probe := purego.NewCallback(func(rows *byte, n uintptr, paths *byte, size uintptr, order *uintptr) uint32 {
		status, _, _ := purego.SyscallN(realSort, uintptr(unsafe.Pointer(rows)), n, uintptr(unsafe.Pointer(paths)), size, uintptr(unsafe.Pointer(order)))
		if size >= uintptr(len(prefix)) && bytes.Equal(unsafe.Slice(paths, len(prefix)), []byte(prefix)) {
			calls.Add(1)
			if uint32(status) != 1 {
				declined.Store(true)
			}
		}
		return uint32(status)
	})
	nativeLibrarySort.Store(probe)
	items := librarySortFixture(max(1024, librarySortMinItems+1))
	for i := range items {
		items[i].Path = prefix + items[i].Path
	}
	want := stableLibraryOrder(items)
	a := &app{}
	a.setLibrary(items)
	if calls.Load() != 1 || declined.Load() {
		t.Fatalf("native catalog sorts: %d, declined %t", calls.Load(), declined.Load())
	}
	checkLibraryRows(t, a.lib.items, want)
	if len(a.lib.tracks) != len(want) {
		t.Fatalf("built %d playback rows, want %d", len(a.lib.tracks), len(want))
	}
	for i, it := range want {
		tr := a.lib.tracks[i]
		if tr.ID != it.Track.ID || tr.LocalPath != it.Path {
			t.Fatalf("playback row %d points to track %d at %q, want %d at %q", i, tr.ID, tr.LocalPath, it.Track.ID, it.Path)
		}
	}
	// Reopening an index already in order and sorting a small list avoid crossing the ABI.
	sortDownloads(items)
	small := slices.Clone(items[:2])
	small[0], small[1] = small[1], small[0]
	small[0].At = small[1].At.Add(-time.Second)
	smallWant := stableLibraryOrder(small)
	sortDownloads(small)
	checkLibraryRows(t, small, smallWant)
	if calls.Load() != 1 {
		t.Fatalf("already ordered or small library reached Rust: %d calls", calls.Load())
	}
	// Appending one recent track to an index or exchanging two distant rows needs no native plan.
	moved := append(slices.Clone(want[1:]), want[0])
	movedWant := stableLibraryOrder(moved)
	sortDownloads(moved)
	checkLibraryRows(t, moved, movedWant)
	swapped := slices.Clone(want)
	i, j := len(swapped)/4, 3*len(swapped)/4
	swapped[i], swapped[j] = swapped[j], swapped[i]
	swappedWant := stableLibraryOrder(swapped)
	sortDownloads(swapped)
	checkLibraryRows(t, swapped, swappedWant)
	if calls.Load() != 1 {
		t.Fatalf("nearly ordered library reached Rust: %d calls", calls.Load())
	}
}

// An unusable plan or a timestamp requiring Go comparison leaves all rows available to the fallback.
func TestLibrarySortFallback(t *testing.T) {
	previous := nativeLibrarySort.Swap(1)
	t.Cleanup(func() { nativeLibrarySort.Store(previous) })
	if err := loadNativeLibrarySort(t.TempDir()); err == nil || nativeLibrarySort.Load() != 0 {
		t.Fatal("an empty resources directory must select the Go sorter")
	}
	original := librarySortFixture(max(1024, librarySortMinItems+1))
	want := stableLibraryOrder(original)
	items := slices.Clone(original)
	sortDownloads(items)
	checkLibraryRows(t, items, want)
	// Simulate a library that reports success with one repeated index after a valid prefix.
	var calls atomic.Int64
	nativeLibrarySort.Store(purego.NewCallback(func(_ *byte, n uintptr, _ *byte, _ uintptr, out *uintptr) uint32 {
		if n != uintptr(len(want)) {
			return 0
		}
		calls.Add(1)
		indices := unsafe.Slice(out, n)
		for i := range indices {
			indices[i] = uintptr(want[i].Track.ID - 1)
		}
		indices[len(indices)-1] = indices[0]
		return 1
	}))
	items = slices.Clone(original)
	if tryNativeLibrarySort(items) {
		t.Fatal("accepted a duplicate source index")
	}
	checkLibraryRows(t, items, original)
	sortDownloads(items)
	checkLibraryRows(t, items, want)
	if calls.Load() != 2 {
		t.Fatalf("invalid plan calls: got %d, want 2", calls.Load())
	}
	for _, at := range []time.Time{time.Now(), time.Unix(math.MaxInt64, 123)} {
		items = slices.Clone(original)
		items[len(items)-1].At = at
		want := stableLibraryOrder(items)
		sortDownloads(items)
		checkLibraryRows(t, items, want)
	}
	if calls.Load() != 2 {
		t.Fatalf("unsupported timestamps reached Rust: %d calls", calls.Load())
	}
}
