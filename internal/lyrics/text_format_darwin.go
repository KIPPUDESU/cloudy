package lyrics

import (
	"runtime"
	"unsafe"
)

func nativeTextFormat(text string) textFormat {
	lib := nativeLyrics.Load()
	if lib == nil || lib.detectFormat == nil {
		return 0
	}
	n := textFormat(lib.detectFormat(unsafe.StringData(text), uintptr(len(text))))
	runtime.KeepAlive(text)
	if n < formatPlain || n > formatYRC {
		return 0
	}
	return n
}
