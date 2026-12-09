//go:build !darwin

package player

type stereoCall struct{}

func (*analyzer) measureStereoNative(_, _ []float32, _ *[fftSize]float32) bool { return false }
