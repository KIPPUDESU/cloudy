package player

import (
	"runtime"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
)

type kWeightCall [5]uintptr

var nativeKWeight atomic.Uintptr

func (b *kWeightBlock) measureNative(first, second []float32, frames, channels int) bool {
	fn := nativeKWeight.Load()
	if fn == 0 || frames <= 0 || channels <= 0 {
		return false
	}
	if second == nil {
		if frames > len(first)/channels {
			return false
		}
	} else if channels != 2 || frames > len(first) || frames > len(second) {
		return false
	}
	var pin runtime.Pinner
	pin.Pin(b)
	pin.Pin(unsafe.SliceData(first))
	if second != nil {
		pin.Pin(unsafe.SliceData(second))
	}
	defer pin.Unpin()
	b.call = kWeightCall{
		uintptr(unsafe.Pointer(unsafe.SliceData(first))),
		uintptr(unsafe.Pointer(unsafe.SliceData(second))),
		uintptr(frames), uintptr(channels), uintptr(unsafe.Pointer(b)),
	}
	status, _, _ := purego.SyscallN(fn, b.call[:]...)
	b.call = kWeightCall{}
	return uint32(status) == 1
}
