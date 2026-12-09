package player

import (
	"runtime"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
)

type stereoCall [6]uintptr

var nativeStereo atomic.Uintptr

func (an *analyzer) measureStereoNative(l, r []float32, window *[fftSize]float32) bool {
	fn := nativeStereo.Load()
	if fn == 0 || len(l) < fftSize || len(r) < fftSize || window == nil {
		return false
	}
	// The ABI borrows the two channels, the window, and the edges and
	// result in the decoder's stereo block for this call.
	var pin runtime.Pinner
	pin.Pin(unsafe.SliceData(l))
	pin.Pin(unsafe.SliceData(r))
	pin.Pin(window)
	pin.Pin(an.stereoBlock)
	defer pin.Unpin()
	an.call = stereoCall{
		uintptr(unsafe.Pointer(unsafe.SliceData(l))),
		uintptr(unsafe.Pointer(unsafe.SliceData(r))),
		uintptr(unsafe.Pointer(window)),
		uintptr(unsafe.Pointer(&an.edges[0])),
		uintptr(lowBands),
		uintptr(unsafe.Pointer(&an.levels)),
	}
	status, _, _ := purego.SyscallN(fn, an.call[:]...)
	an.call = stereoCall{}
	return uint32(status) == 1
}
