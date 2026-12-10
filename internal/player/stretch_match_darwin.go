package player

import (
	"runtime"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
)

type stretchMatchCall [4]uintptr

var nativeStretchMatch atomic.Uintptr

func (s *stretch) matchOffsetNative(nominal, natural int64) (int64, bool) {
	fn := nativeStretchMatch.Load()
	if fn == 0 || len(s.in) == 0 {
		return 0, false
	}
	samples := unsafe.SliceData(s.in)
	var pin runtime.Pinner
	pin.Pin(samples)
	defer pin.Unpin()
	s.matchCall = stretchMatchCall{
		uintptr(unsafe.Pointer(samples)), uintptr(len(s.in)),
		uintptr(nominal - s.inStart), uintptr(natural - s.inStart),
	}
	result, _, _ := purego.SyscallN(fn, s.matchCall[:]...)
	s.matchCall[0] = 0
	offset := int64(int32(result))
	return offset, offset >= -stretchSeek && offset <= stretchSeek
}
