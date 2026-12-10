package player

import (
	"math"
	"slices"
	"unsafe"

	"netease-music-mygo/internal/netease"
)

// The planner replaces the start of the requested IDs with the positions to
// append. Track metadata and the current track never cross the boundary.
func nativeAppendTracks(p *Player, tracks []netease.Track) bool {
	lib := nativeQueue.Load()
	if lib == nil || lib.appendTracks == nil || len(tracks) > math.MaxInt/8-len(p.queue) {
		return false
	}
	if len(tracks) == 0 {
		return true
	}
	// A caller can lend us part of the catalog's spare capacity. The original
	// loop reads each request after earlier appends have written to that space.
	spare := p.queue[len(p.queue):cap(p.queue)]
	if len(spare) != 0 {
		first := uintptr(unsafe.Pointer(&tracks[0]))
		last := uintptr(unsafe.Pointer(&tracks[len(tracks)-1]))
		if first <= uintptr(unsafe.Pointer(&spare[len(spare)-1])) && last >= uintptr(unsafe.Pointer(&spare[0])) {
			return false
		}
	}
	ids := make([]int64, len(p.queue)+len(tracks))
	for i := range p.queue {
		ids[i] = p.queue[i].ID
	}
	request := ids[len(p.queue):]
	for i := range tracks {
		request[i] = tracks[i].ID
	}
	n := lib.appendTracks(unsafe.SliceData(ids), uintptr(len(p.queue)), uintptr(len(tracks)))
	if n < 0 || n > len(tracks) {
		return false
	}
	added := request[:n]
	last := int64(-1)
	for _, i := range added {
		if i <= last || i >= int64(len(tracks)) {
			return false
		}
		last = i
	}
	p.queue = slices.Grow(p.queue, n)
	p.order = slices.Grow(p.order, n)
	for _, i := range added {
		p.appendTrack(tracks[i])
	}
	return true
}
