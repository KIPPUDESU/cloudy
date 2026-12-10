package app

import (
	"math"
	"runtime"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"netease-music-mygo/internal/download"
	"netease-music-mygo/internal/local"
	"netease-music-mygo/internal/native"
)

var nativeLibrarySort atomic.Uintptr

// Each operation has its own symbol, so an older bundle can still supply
// sorting while the Go scanner handles files.
func loadNativeLibrary(resources string) error {
	handle, err := native.OpenLibrary(resources, "libcloudy_library.dylib")
	var sortFn, paths, reuse uintptr
	match := registerLibraryMatch(handle)
	lyrics := local.RegisterNativeLyricSources(handle)
	tags := local.RegisterNativeTags(handle)
	if err == nil {
		sortFn, err = purego.Dlsym(handle, "cloudy_library_sort_v1")
		paths, _ = purego.Dlsym(handle, "cloudy_library_scan_paths_v1")
		reuse, _ = purego.Dlsym(handle, "cloudy_library_scan_reuse_v1")
		if sortFn == 0 && paths == 0 && reuse == 0 && !match && !lyrics && !tags {
			purego.Dlclose(handle)
		} else {
			err = nil
		}
	}
	nativeLibrarySort.Store(sortFn)
	nativeLibraryScanPaths.Store(paths)
	nativeLibraryScanReuse.Store(reuse)
	return err
}

func libraryTimeRepresentable(at time.Time) bool {
	return at == at.Round(0) && (at.Unix() < 0) == at.Before(time.Unix(0, 0))
}

const librarySortMinItems = 256

// Each row ends at a byte offset in the concatenated paths.
type librarySortRow struct {
	seconds int64
	nanos   uint64
	end     uintptr
}

func tryNativeLibrarySort(items []download.Item) bool {
	fn := nativeLibrarySort.Load()
	if fn == 0 || len(items) < librarySortMinItems {
		return false
	}
	size := 0
	for i := range items {
		at := items[i].At
		// The Unix seconds of an extreme time.Time can wrap past the
		// epoch. Such a key, or one with a monotonic clock, needs Go.
		if !libraryTimeRepresentable(at) || len(items[i].Path) > math.MaxInt-size {
			return false
		}
		size += len(items[i].Path)
	}
	rows := make([]librarySortRow, len(items))
	paths := make([]byte, 0, size)
	for i := range items {
		it := &items[i]
		paths = append(paths, it.Path...)
		rows[i] = librarySortRow{it.At.Unix(), uint64(it.At.Nanosecond()), uintptr(len(paths))}
	}
	order := make([]int, len(items))
	var pin runtime.Pinner
	pin.Pin(unsafe.SliceData(rows))
	pin.Pin(unsafe.SliceData(order))
	if len(paths) > 0 {
		pin.Pin(unsafe.SliceData(paths))
	}
	defer pin.Unpin()
	status, _, _ := purego.SyscallN(fn,
		uintptr(unsafe.Pointer(unsafe.SliceData(rows))), uintptr(len(rows)),
		uintptr(unsafe.Pointer(unsafe.SliceData(paths))), uintptr(len(paths)),
		uintptr(unsafe.Pointer(unsafe.SliceData(order))),
	)
	return uint32(status) == 1 && applyLibraryOrder(items, order)
}

// The stable order is strict when original positions break ties. Checking
// that order also rules out duplicate and missing indices before any move.
func applyLibraryOrder(items []download.Item, order []int) bool {
	if len(order) != len(items) {
		return false
	}
	prev := -1
	for _, src := range order {
		if src < 0 || src >= len(items) {
			return false
		}
		if prev >= 0 {
			cmp := compareDownloadItems(&items[prev], &items[src])
			if cmp > 0 || cmp == 0 && prev >= src {
				return false
			}
		}
		prev = src
	}
	// Move each cycle with a single saved item. Mark finished destinations
	// by setting their source to themselves.
	for start, src := range order {
		if src == start {
			continue
		}
		saved := items[start]
		dst := start
		for src != start {
			items[dst] = items[src]
			order[dst] = dst
			dst = src
			src = order[dst]
		}
		items[dst] = saved
		order[dst] = dst
	}
	return true
}
