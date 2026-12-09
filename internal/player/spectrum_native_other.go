//go:build !darwin

package player

type spectrumCall struct{}

func (*spectrum) measureBandsNative() bool { return false }
