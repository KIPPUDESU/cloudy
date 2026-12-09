package player

import (
	"math/rand/v2"
	"unsafe"
)

func nativeShuffle(order []int, first int) bool {
	lib := nativeQueue.Load()
	return lib != nil && lib.shuffle != nil &&
		lib.shuffle(unsafe.SliceData(order), uintptr(len(order)), first, rand.Uint64()) == 1
}
