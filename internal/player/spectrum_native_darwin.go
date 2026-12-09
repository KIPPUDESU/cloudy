package player

import (
	"runtime"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
)

type spectrumCall [4]uintptr

var nativeSpectrum atomic.Uintptr

func (s *spectrum) measureBandsNative() bool {
	fn := nativeSpectrum.Load()
	if fn == 0 || len(s.acc) != fftSize {
		return false
	}
	// The decoder owns both buffers until the measured bands are copied
	// to the ring. Pin the standalone pointer-free block and the mono input.
	var pin runtime.Pinner
	pin.Pin(s.spectrumBlock)
	pin.Pin(unsafe.SliceData(s.acc))
	defer pin.Unpin()
	s.call = spectrumCall{
		uintptr(unsafe.Pointer(unsafe.SliceData(s.acc))),
		uintptr(unsafe.Pointer(&s.window[0])),
		uintptr(unsafe.Pointer(&s.edges[0])),
		uintptr(unsafe.Pointer(&s.bands[0])),
	}
	status, _, _ := purego.SyscallN(fn, s.call[:]...)
	s.call = spectrumCall{}
	return uint32(status) == 1
}
