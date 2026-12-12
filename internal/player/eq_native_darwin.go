package player

import (
	"github.com/ebitengine/purego"
	"runtime"
	"sync/atomic"
	"unsafe"
)

var nativeBiquad atomic.Uintptr

type biquadCall [5]uintptr

func registerNativeBiquad(handle uintptr) {
	if handle == 0 {
		nativeBiquad.Store(0)
		return
	}
	fn, _ := purego.Dlsym(handle, "cloudy_audio_biquad_v1")
	nativeBiquad.Store(fn)
}
func (s *shaper) nativeFilterBlock(samples []float32) bool {
	fn := nativeBiquad.Load()
	if fn == 0 || len(samples) < 2 {
		return false
	}
	var p runtime.Pinner
	p.Pin(unsafe.SliceData(samples))
	p.Pin(&s.filters[0])
	p.Pin(&s.state[0][0])
	defer p.Unpin()
	c := biquadCall{uintptr(unsafe.Pointer(unsafe.SliceData(samples))), uintptr(len(samples) / 2), uintptr(unsafe.Pointer(&s.filters[0])), uintptr(unsafe.Pointer(&s.state[0][0])), uintptr(len(s.filters))}
	st, _, _ := purego.SyscallN(fn, c[:]...)
	return uint32(st) == 1
}
