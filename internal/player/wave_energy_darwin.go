package player

import (
	"github.com/ebitengine/purego"
	"runtime"
	"sync/atomic"
	"unsafe"
)

type waveEnergy struct {
	sum  float64
	call waveEnergyCall
}
type waveEnergyCall [4]uintptr

var nativeWaveEnergy atomic.Uintptr

func (e *waveEnergy) addNative(samples []float32, channels int) bool {
	fn := nativeWaveEnergy.Load()
	if fn == 0 || len(samples) == 0 || channels <= 0 {
		return false
	}
	var p runtime.Pinner
	p.Pin(unsafe.SliceData(samples))
	p.Pin(e)
	defer p.Unpin()
	e.call = waveEnergyCall{uintptr(unsafe.Pointer(unsafe.SliceData(samples))), uintptr(len(samples)), uintptr(channels), uintptr(unsafe.Pointer(&e.sum))}
	st, _, _ := purego.SyscallN(fn, e.call[:]...)
	e.call = waveEnergyCall{}
	return uint32(st) == 1
}
