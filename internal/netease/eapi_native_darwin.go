package netease

import (
	"runtime"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
	"netease-music-mygo/internal/native"
)

var nativeEAPI atomic.Uintptr

type eapiCall [6]uintptr

func LoadNativeEAPI(resources string) error {
	handle, err := native.OpenLibrary(resources, "libcloudy_netease.dylib")
	if err != nil {
		return err
	}
	fn, err := purego.Dlsym(handle, "cloudy_netease_eapi_v1")
	if err != nil {
		purego.Dlclose(handle)
		return err
	}
	nativeEAPI.Store(fn)
	return nil
}

func nativeEAPIEncrypt(path string, jsonData []byte) (string, bool) {
	fn := nativeEAPI.Load()
	if fn == 0 {
		return "", false
	}
	need := ((len(path) + len(jsonData) + 80 + 15) / 16) * 32
	if need < 32 {
		need = 32
	}
	pathData := []byte(path)
	out := make([]byte, need)
	var p runtime.Pinner
	p.Pin(unsafe.SliceData(pathData))
	p.Pin(unsafe.SliceData(jsonData))
	p.Pin(unsafe.SliceData(out))
	defer p.Unpin()
	c := eapiCall{uintptr(unsafe.Pointer(unsafe.SliceData(pathData))), uintptr(len(pathData)), uintptr(unsafe.Pointer(unsafe.SliceData(jsonData))), uintptr(len(jsonData)), uintptr(unsafe.Pointer(unsafe.SliceData(out))), uintptr(len(out))}
	n, _, _ := purego.SyscallN(fn, c[:]...)
	if int64(n) < 0 || n > uintptr(len(out)) {
		return "", false
	}
	return string(out[:n]), true
}
