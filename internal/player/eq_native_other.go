//go:build !darwin

package player

func (s *shaper) nativeFilterBlock([]float32) bool { return false }
