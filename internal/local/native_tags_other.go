//go:build !darwin

package local

func tryNativeTags(int, []byte, *Song) bool { return false }
