package local

import (
	"math"
	"runtime"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
)

var lyricPlanFn, id3LyricsFn atomic.Uintptr

// RegisterNativeLyricSources binds the optional operations in the application's
// library handle. Earlier libraries use the ordinary Go implementations.
func RegisterNativeLyricSources(handle uintptr) bool {
	var plan, frame uintptr
	if handle != 0 {
		plan, _ = purego.Dlsym(handle, "cloudy_library_lyric_sources_v1")
		frame, _ = purego.Dlsym(handle, "cloudy_library_id3_lyrics_v1")
	}
	lyricPlanFn.Store(plan)
	id3LyricsFn.Store(frame)
	return plan != 0 || frame != 0
}

func nativeLyricPlan(path string, id int64) (lyricPlan, bool) {
	fn := lyricPlanFn.Load()
	if fn == 0 {
		return lyricPlan{}, false
	}
	var p lyricPlan
	data := unsafe.StringData(path)
	var pin runtime.Pinner
	if len(path) != 0 {
		pin.Pin(data)
	}
	pin.Pin(&p)
	defer pin.Unpin()
	status, _, _ := purego.SyscallN(fn, uintptr(unsafe.Pointer(data)), uintptr(len(path)), uintptr(id), uintptr(unsafe.Pointer(&p)))
	if uint32(status) != 1 || p.stemLen > uintptr(len(path)) {
		return lyricPlan{}, false
	}
	return p, true
}

func nativeID3Lyrics(b []byte, synced bool) (string, bool) {
	fn := id3LyricsFn.Load()
	if fn == 0 {
		return "", false
	}
	var kind uintptr
	if synced {
		kind = 1
	}
	var pin runtime.Pinner
	data := unsafe.SliceData(b)
	if len(b) > 0 {
		pin.Pin(data)
	}
	defer pin.Unpin()
	out := make([]byte, len(b))
	for attempt := 0; attempt < 2; attempt++ {
		dst := unsafe.SliceData(out)
		if len(out) > 0 {
			pin.Pin(dst)
		}
		n, _, _ := purego.SyscallN(fn, kind, uintptr(unsafe.Pointer(data)), uintptr(len(b)), uintptr(unsafe.Pointer(dst)), uintptr(len(out)))
		if n <= uintptr(len(out)) {
			return string(out[:n]), true
		}
		// Each five-byte SYLT piece adds at most a timestamp and a newline.
		// Both single-byte and UTF-16 text may also expand into UTF-8.
		if n > math.MaxInt || n/4 > uintptr(len(b)) || attempt != 0 {
			break
		}
		out = make([]byte, n)
	}
	return "", false
}
