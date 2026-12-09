//go:build !darwin

package player

type chromaCall struct{}

func (*analyzer) measureChromaNative() bool { return false }
