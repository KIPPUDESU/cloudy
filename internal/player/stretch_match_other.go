//go:build !darwin

package player

type stretchMatchCall struct{}

func (*stretch) matchOffsetNative(_, _ int64) (int64, bool) { return 0, false }
