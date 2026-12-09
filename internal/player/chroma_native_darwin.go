package player

import (
	"runtime"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
)

type chromaCall [5]uintptr

var nativeChroma atomic.Uintptr

func (an *analyzer) measureChromaNative() bool {
	fn := nativeChroma.Load()
	if fn == 0 || len(an.keyAcc) != anKeySize {
		return false
	}
	// A Go complex128 stores the real and imaginary f64 in the order of
	// the native FFT's two-component bins. The decoder owns the scratch.
	bins := an.chromaScratch()
	var pin runtime.Pinner
	pin.Pin(unsafe.SliceData(an.keyAcc))
	pin.Pin(an.chromaBlock)
	pin.Pin(unsafe.SliceData(bins))
	defer pin.Unpin()
	an.chromaArgs = chromaCall{
		uintptr(unsafe.Pointer(unsafe.SliceData(an.keyAcc))),
		uintptr(unsafe.Pointer(&an.keyWin[0])),
		uintptr(unsafe.Pointer(&an.keyClass[0])),
		uintptr(unsafe.Pointer(unsafe.SliceData(bins))),
		uintptr(unsafe.Pointer(&an.energy[0])),
	}
	status, _, _ := purego.SyscallN(fn, an.chromaArgs[:]...)
	an.chromaArgs = chromaCall{}
	return uint32(status) == 1
}
