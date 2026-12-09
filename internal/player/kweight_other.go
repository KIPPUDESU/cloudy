//go:build !darwin

package player

type kWeightCall struct{}

func (*kWeightBlock) measureNative(_, _ []float32, _, _ int) bool { return false }
