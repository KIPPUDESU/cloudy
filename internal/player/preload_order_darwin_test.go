package player

import (
	"testing"

	"netease-music-mygo/internal/netease"
)

// Polling the next transition shares the native end-of-song rules without crossing into Rust every tick.
func TestRustAutomaticTargetFollowsQueueChanges(t *testing.T) {
	lib := useTestRustQueue(t)
	if lib.navigate == nil {
		t.Fatal("missing navigation symbol")
	}
	counted := *lib
	calls := 0
	counted.navigate = func(event uint8, at, count, repeat int, feed, again bool) int {
		if navigationEvent(event) != navEnded {
			t.Fatalf("planned event %d", event)
		}
		calls++
		return lib.navigate(event, at, count, repeat, feed, again)
	}
	nativeQueue.Store(&counted)
	p := queued(1, 7, 8)
	check := func(want, total int) {
		t.Helper()
		for range 3 {
			if got := p.automaticPosition(); got != want || calls != total {
				t.Fatalf("row %d, calls %d; want %d, %d", got, calls, want, total)
			}
		}
	}
	check(navPause, 1)
	p.repeat = RepeatAll
	check(0, 2)
	p.feed = func(func([]netease.Track)) {}
	check(navWait, 3)
	p.appendTracks([]netease.Track{{ID: 9}})
	check(2, 4)
	p.at = 0
	check(1, 5)
	p.repeat = RepeatOne
	check(navReplay, 6)
}
