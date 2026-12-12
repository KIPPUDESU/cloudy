package player

import (
	"github.com/ebitengine/purego"
	"runtime"
	"sync/atomic"
	"unsafe"
)

var nativeGain atomic.Uintptr

type gainCall [6]uintptr

func registerNativeGain(handle uintptr) {
	if handle == 0 {
		nativeGain.Store(0)
		return
	}
	fn, _ := purego.Dlsym(handle, "cloudy_audio_gain_v1")
	nativeGain.Store(fn)
}
func nativeGainBlock(samples []float32, from, length, pos int64, mode int) bool {
	fn := nativeGain.Load()
	if fn == 0 || len(samples) < 2 {
		return false
	}
	var p runtime.Pinner
	p.Pin(unsafe.SliceData(samples))
	defer p.Unpin()
	c := gainCall{uintptr(unsafe.Pointer(unsafe.SliceData(samples))), uintptr(len(samples) / 2), uintptr(from), uintptr(length), uintptr(pos), uintptr(mode)}
	st, _, _ := purego.SyscallN(fn, c[:]...)
	return uint32(st) == 1
}
