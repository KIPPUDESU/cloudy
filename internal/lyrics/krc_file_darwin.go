package lyrics

import (
	"runtime"
	"strings"
	"unsafe"
)

func nativeKRCText(content string) (string, bool) {
	lib := nativeLyrics.Load()
	if lib == nil || lib.unpackKRC == nil {
		return "", false
	}
	var size uintptr
	buf := lib.unpackKRC(unsafe.StringData(content), uintptr(len(content)), &size)
	runtime.KeepAlive(content)
	if buf == nil {
		return "", false
	}
	defer lib.free(buf, size)
	if size == 0 || size >= krcTextLimit {
		return "", false
	}
	return strings.TrimPrefix(string(unsafe.Slice(buf, size)), "\uFEFF"), true
}
