//go:build !darwin

package app

import (
	"iter"

	"netease-music-mygo/internal/netease"
)

type nativeLocalMatch struct{}

func buildNativeLocalMatch(iter.Seq2[*netease.Track, string]) *nativeLocalMatch { return nil }
func (*nativeLocalMatch) fileFor(netease.Track) string                          { return "" }
