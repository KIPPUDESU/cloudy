package app

import (
	"runtime"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
	"netease-music-mygo/internal/native"
)

var nativeStorage atomic.Uintptr

type storageCall [5]uintptr

func loadNativeStorage(resources string) error {
	h, err := native.OpenLibrary(resources, "libcloudy_storage.dylib")
	if err != nil {
		return err
	}
	fn, err := purego.Dlsym(h, "cloudy_storage_write_atomic_v1")
	if err != nil {
		purego.Dlclose(h)
		return err
	}
	nativeStorage.Store(fn)
	return nil
}

func writeAtomicNative(path string, data []byte, mode uint32) bool {
	fn := nativeStorage.Load()
	if fn == 0 || path == "" {
		return false
	}
	var pin runtime.Pinner
	pin.Pin(unsafe.StringData(path))
	pin.Pin(unsafe.SliceData(data))
	defer pin.Unpin()
	c := storageCall{
		uintptr(unsafe.Pointer(unsafe.StringData(path))), uintptr(len(path)),
		uintptr(unsafe.Pointer(unsafe.SliceData(data))), uintptr(len(data)), uintptr(mode),
	}
	status, _, _ := purego.SyscallN(fn, c[:]...)
	return uint32(status) == 1
}
