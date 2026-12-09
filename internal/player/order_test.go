package player

import (
	"slices"
	"testing"
)

// An invalid saved order leaves the active radio alone; a room with the same order uses catalog order.
func TestBrokenSessionAndRoomOrder(t *testing.T) {
	p := queued(1, 71, 82, 93)
	p.radio = "fm:DEFAULT"
	tracks := slices.Clone(p.queue)
	for _, order := range [][]int{{0, 1, 1}, {0, 1, -1}, {0, 1, 3}, {1, 0}} {
		s := Session{Queue: tracks, Order: order, At: 1}
		if p.Restore(s) || p.Radio() != "fm:DEFAULT" || p.at != 1 || p.Current().ID != 82 || !slices.Equal(p.order, []int{0, 1, 2}) {
			t.Fatalf("invalid saved order %v replaced current radio or queue", order)
		}
	}
	p.radio = ""
	gen := p.gen
	p.Share(tracks, []int{2, 1, 2}, ModeShuffle, 1, 0, true)
	if p.gen != gen || p.Current().ID != 82 || p.at != 1 || !slices.Equal(p.order, []int{0, 1, 2}) {
		t.Fatalf("invalid room order: current %d at %d in %v", p.Current().ID, p.at, p.order)
	}
}
