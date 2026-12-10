package app

import (
	"iter"
	"runtime"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"

	"netease-music-mygo/internal/netease"
)

type libraryMatchFunctions struct{ new, find, drop uintptr }

var nativeLibraryMatch atomic.Pointer[libraryMatchFunctions]

// A snapshot must use its own library's lookup and destructor after a reload.
func registerLibraryMatch(handle uintptr) bool {
	if handle != 0 {
		newFn, _ := purego.Dlsym(handle, "cloudy_library_match_new_v1")
		find, _ := purego.Dlsym(handle, "cloudy_library_match_find_v1")
		drop, _ := purego.Dlsym(handle, "cloudy_library_match_drop_v1")
		if newFn != 0 && find != 0 && drop != 0 {
			nativeLibraryMatch.Store(&libraryMatchFunctions{newFn, find, drop})
			return true
		}
	}
	nativeLibraryMatch.Store(nil)
	return false
}

type nativeLocalMatch struct {
	functions    *libraryMatchFunctions
	handle       uintptr
	paths        []string
	minID, maxID int64
	hasNames     bool
}

// libraryMatchRow mirrors MatchRow in Rust. The keys are concatenated in one
// byte buffer; the source path stays in Go and is retrieved by row number.
type libraryMatchRow struct {
	id, duration int64
	keyEnd       uintptr
}

func buildNativeLocalMatch(entries iter.Seq2[*netease.Track, string]) *nativeLocalMatch {
	fns := nativeLibraryMatch.Load()
	if fns == nil {
		return nil
	}
	idx := &nativeLocalMatch{functions: fns}
	// Size both the temporary ABI buffers and the retained paths before
	// copying a large catalog. Titles longer than the estimate can grow it.
	count, keyBytes := 0, 0
	for tr := range entries {
		count++
		if tr.ID > 0 {
			if idx.minID == 0 || tr.ID < idx.minID {
				idx.minID = tr.ID
			}
			idx.maxID = max(idx.maxID, tr.ID)
		} else if len(tr.Artists) > 0 {
			keyBytes += min(128, len(tr.Name)) + min(64, len(tr.Artists[0].Name)) + 1
		}
	}
	rows := make([]libraryMatchRow, 0, count)
	keys := make([]byte, 0, keyBytes)
	idx.paths = make([]string, 0, count)
	for tr, path := range entries {
		if tr.ID <= 0 {
			start := len(keys)
			keys = appendLocalMatchKey(keys, tr)
			if len(keys) == start {
				continue
			}
			idx.hasNames = true
		}
		rows = append(rows, libraryMatchRow{tr.ID, tr.Duration, uintptr(len(keys))})
		idx.paths = append(idx.paths, path)
	}
	if len(rows) == 0 {
		return idx
	}
	var pin runtime.Pinner
	pin.Pin(unsafe.SliceData(rows))
	if len(keys) > 0 {
		pin.Pin(unsafe.SliceData(keys))
	}
	defer pin.Unpin()
	handle, _, _ := purego.SyscallN(fns.new,
		uintptr(unsafe.Pointer(unsafe.SliceData(rows))), uintptr(len(rows)),
		uintptr(unsafe.Pointer(unsafe.SliceData(keys))), uintptr(len(keys)))
	if handle == 0 {
		return nil
	}
	idx.handle = handle
	// The cleanup holds only native addresses, so it cannot retain idx.
	runtime.AddCleanup(idx, func(arg [2]uintptr) { purego.SyscallN(arg[0], arg[1]) }, [2]uintptr{fns.drop, handle})
	return idx
}

func (idx *nativeLocalMatch) fileFor(t netease.Track) string {
	if idx.handle == 0 {
		return ""
	}
	// A known ID needs no name normalization. Skip that lookup for a song
	// outside the catalog's ID range, as when the catalog only has tags.
	if idx.minID > 0 && t.ID >= idx.minID && t.ID <= idx.maxID {
		if path := idx.find(t.ID, 0, nil); path != "" {
			return path
		}
	}
	if !idx.hasNames || t.Duration <= 0 {
		return ""
	}
	key := appendLocalMatchKey(nil, &t)
	if len(key) == 0 {
		return ""
	}
	return idx.find(0, t.Duration, key)
}

func (idx *nativeLocalMatch) find(id, duration int64, key []byte) string {
	var pin runtime.Pinner
	if len(key) > 0 {
		pin.Pin(unsafe.SliceData(key))
		defer pin.Unpin()
	}
	row, _, _ := purego.SyscallN(idx.functions.find, idx.handle, uintptr(id), uintptr(duration),
		uintptr(unsafe.Pointer(unsafe.SliceData(key))), uintptr(len(key)))
	runtime.KeepAlive(idx)
	if row == 0 || row > uintptr(len(idx.paths)) {
		return ""
	}
	return idx.paths[row-1]
}
