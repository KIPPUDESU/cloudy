//go:build !darwin

package player

type edgeCall struct{}

func (*edgeMeter) measureNative() bool { return false }
