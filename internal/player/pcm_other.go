//go:build !darwin

package player

type pcmCall struct{}

func LoadNativeAudio(string) error { return nil }

func (*wavStream) decodePCMNative([]byte, []float32) bool { return false }
