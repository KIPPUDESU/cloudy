package player

import (
	"testing"
	"time"
)

// A manual Next wraps in sequential mode, but a crossfade at the final row must let playback stop there.
func TestCrossfadeUsesAutomaticQueueEnd(t *testing.T) {
	p, ch := gaplessPlayer(t)
	p.Crossfade = func() time.Duration { return 3 * time.Second }
	p.Jump(1)
	finishNavigation(t, p, ch)

	p.SetMode(ModeLoop)
	p.nearEnd(10 * time.Second)
	waitPreload(t, p, ch)
	p.nearEnd(5 * time.Second)
	if p.pre.id != 1 || !p.isArmed() {
		t.Fatal("loop did not prepare a crossfade to the first song")
	}
	p.SetMode(ModeOrder)
	p.nearEnd(time.Second)
	if p.Current().ID != 2 || p.pre != nil || p.isArmed() || p.fadeInNext != 0 {
		t.Fatal("sequential playback still prepared or took the wraparound crossfade")
	}
	p.ended()
	if p.Playing() || p.Current().ID != 2 {
		t.Fatal("the final song did not stop in place")
	}
	p.Next()
	finishNavigation(t, p, ch)
	if !p.Playing() || p.Current().ID != 1 {
		t.Fatal("manual next at the queue end did not play the first song")
	}
}
