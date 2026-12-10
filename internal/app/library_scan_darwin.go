package app

import (
	"math"
	"os"
	"runtime"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"

	"netease-music-mygo/internal/download"
)

var nativeLibraryScanPaths, nativeLibraryScanReuse atomic.Uintptr

func tryNativeLibraryScanPaths(keys []string, indexed int, sources []int) bool {
	fn := nativeLibraryScanPaths.Load()
	if fn == 0 {
		return false
	}
	size := 0
	for _, key := range keys {
		if len(key) > math.MaxInt-size {
			return false
		}
		size += len(key)
	}
	ends := make([]uintptr, len(keys))
	data := make([]byte, 0, size)
	for i, key := range keys {
		data = append(data, key...)
		ends[i] = uintptr(len(data))
	}
	var pin runtime.Pinner
	pin.Pin(unsafe.SliceData(ends))
	pin.Pin(unsafe.SliceData(sources))
	if len(data) > 0 {
		pin.Pin(unsafe.SliceData(data))
	}
	defer pin.Unpin()
	status, _, _ := purego.SyscallN(fn,
		uintptr(unsafe.Pointer(unsafe.SliceData(ends))), uintptr(indexed), uintptr(len(sources)),
		uintptr(unsafe.Pointer(unsafe.SliceData(data))), uintptr(len(data)), uintptr(unsafe.Pointer(unsafe.SliceData(sources))),
	)
	if uint32(status) != 1 {
		return false
	}
	for i, src := range sources {
		if src < libraryScanDuplicate || src >= indexed || (src >= 0 && keys[src] != keys[indexed+i]) {
			return false
		}
	}
	return true
}

// The layout matches ScanStampPair in rust/library.
type libraryScanStampPair struct {
	oldSize, newSize       int64
	oldSeconds, newSeconds int64
	oldNanos, newNanos     uint32
	flags                  uint32
}

type libraryScanStamps [libraryScanBatchSize]libraryScanStampPair

func (pairs *libraryScanStamps) tryReuse(indexed []download.Item, sources []int, info []os.FileInfo, reuse []byte) bool {
	fn := nativeLibraryScanReuse.Load()
	if fn == 0 {
		return false
	}
	known := false
	for i, src := range sources {
		if src < 0 || info[i] == nil {
			pairs[i].flags = 0
			continue
		}
		it := &indexed[src]
		at := info[i].ModTime()
		if !libraryTimeRepresentable(it.At) || !libraryTimeRepresentable(at) {
			return false
		}
		flags := uint32(0)
		if it.Numbered {
			flags |= 1
		}
		if it.Keyed {
			flags |= 2
		}
		if it.Grouped {
			flags |= 4
		}
		pairs[i] = libraryScanStampPair{it.Size, info[i].Size(), it.At.Unix(), at.Unix(),
			uint32(it.At.Nanosecond()), uint32(at.Nanosecond()), flags}
		known = true
	}
	if !known {
		return false
	}
	var pin runtime.Pinner
	pin.Pin(&pairs[0])
	pin.Pin(unsafe.SliceData(reuse))
	defer pin.Unpin()
	status, _, _ := purego.SyscallN(fn, uintptr(unsafe.Pointer(&pairs[0])), uintptr(len(sources)),
		uintptr(unsafe.Pointer(unsafe.SliceData(reuse))))
	if uint32(status) != 1 {
		return false
	}
	for _, decision := range reuse {
		if decision > 1 {
			return false
		}
	}
	return true
}
