//go:build !darwin

package app

func loadNativeStorage(string) error                { return nil }
func writeAtomicNative(string, []byte, uint32) bool { return false }
