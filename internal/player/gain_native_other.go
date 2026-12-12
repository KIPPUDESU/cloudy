//go:build !darwin

package player

func registerNativeGain(uintptr)                               {}
func nativeGainBlock([]float32, int64, int64, int64, int) bool { return false }
