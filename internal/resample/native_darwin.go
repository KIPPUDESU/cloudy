package resample

import (
	"github.com/ebitengine/purego"
	"runtime"
	"sync/atomic"
	"unsafe"
)

var native atomic.Uintptr

type call [6]uintptr

func register(handle uintptr) {
	if handle == 0 {
		native.Store(0)
		return
	}
	fn, _ := purego.Dlsym(handle, "cloudy_audio_resample_v1")
	native.Store(fn)
}
func nativeRun(in, out []float32, step float64, base int64, phase *float64) int {
	fn := native.Load()
	if fn == 0 {
		return -1
	}
	var p runtime.Pinner
	p.Pin(unsafe.SliceData(in))
	p.Pin(unsafe.SliceData(out))
	p.Pin(phase)
	defer p.Unpin()
	c := call{uintptr(unsafe.Pointer(unsafe.SliceData(in))), uintptr(len(in)), uintptr(unsafe.Pointer(unsafe.SliceData(out))), uintptr(len(out)), uintptr(mathFloat64bits(step)), uintptr(unsafe.Pointer(phase))}
	status, _, _ := purego.SyscallN(fn, c[:]...)
	return int(status)
}
func mathFloat64bits(v float64) uint64 { return *(*uint64)(unsafe.Pointer(&v)) }
