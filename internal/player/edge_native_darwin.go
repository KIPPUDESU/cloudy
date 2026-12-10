package player

import (
	"runtime"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
)

type edgeCall [7]uintptr

var nativeEdge atomic.Uintptr

func (m *edgeMeter) measureNative() bool {
	fn := nativeEdge.Load()
	if fn == 0 || len(m.acc) != keySize || len(m.buf) != keySize {
		return false
	}
	mono, bins := unsafe.SliceData(m.acc), unsafe.SliceData(m.buf)
	var pin runtime.Pinner
	pin.Pin(mono)
	pin.Pin(bins)
	pin.Pin(m.edgeBlock)
	defer pin.Unpin()
	m.call = edgeCall{
		uintptr(unsafe.Pointer(mono)), uintptr(unsafe.Pointer(&m.win[0])),
		uintptr(unsafe.Pointer(&m.class[0])), uintptr(unsafe.Pointer(&m.band[0])),
		uintptr(unsafe.Pointer(bins)), uintptr(unsafe.Pointer(&m.chroma[0])),
		uintptr(unsafe.Pointer(&m.energy[0])),
	}
	status, _, _ := purego.SyscallN(fn, m.call[:]...)
	m.call = edgeCall{}
	return uint32(status) == 1
}
