//go:build !darwin

package player

import "netease-music-mygo/internal/netease"

func LoadNativeQueue(string) error { return nil }

func nativePlaceNext(*Player, []netease.Track) (int, bool) { return 0, false }

func nativeAppendTracks(*Player, []netease.Track) bool { return false }

func nativeRemoveAt(*Player, int) bool       { return false }
func nativeReorder(*Player, []int, int) bool { return false }

func nativeFullOrder([]int) (bool, bool) { return false, false }

func nativeShuffle([]int, int) bool                               { return false }
func nativeNavigation(*Player, navigationEvent, bool) (int, bool) { return 0, false }

func nativeTransport(transportCommand, transportState) (transportAction, bool) {
	return transportIdle, false
}
