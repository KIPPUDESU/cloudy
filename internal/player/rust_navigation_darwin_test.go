package player

import (
	"slices"
	"testing"
	"time"

	"netease-music-mygo/internal/netease"
)

// Both planners follow the same end-of-queue and replay rules, including a paused next row.
func TestRustNavigationDecisions(t *testing.T) {
	lib := useTestRustQueue(t)
	if lib.navigate == nil {
		t.Fatal("navigation symbol is missing")
	}
	for _, tc := range []struct {
		name        string
		event       navigationEvent
		count, at   int
		repeat      RepeatMode
		feed, again bool
		want        int
	}{
		{"empty next", navNext, 0, -1, RepeatOff, false, false, navIdle},
		{"empty previous", navPrevious, 0, -1, RepeatOff, true, true, navIdle},
		{"uncued next", navNext, 2, -1, RepeatOne, false, false, 0},
		{"uncued previous", navPrevious, 2, -1, RepeatAll, false, false, 1},
		{"manual skip repeat one", navNext, 3, 1, RepeatOne, false, true, 2},
		{"manual wrap", navNext, 2, 1, RepeatOff, false, false, 0},
		{"previous wraps on radio", navPrevious, 3, 0, RepeatOne, true, true, 2},
		{"previous skips backwards", navPrevious, 3, 2, RepeatOff, false, false, 1},
		{"radio skip", navNext, 1, 0, RepeatOne, true, false, navWait},
		{"finish queue", navEnded, 2, 1, RepeatOff, false, false, navPause},
		{"finish in loop", navEnded, 2, 1, RepeatAll, false, false, 0},
		{"finish radio in loop", navEnded, 2, 1, RepeatAll, true, false, navWait},
		{"repeat before radio", navEnded, 2, 1, RepeatOne, true, false, navReplay},
		{"again before radio", navEnded, 2, 1, RepeatOff, true, true, navReplay},
		{"finish before end", navEnded, 3, 1, RepeatOff, true, false, 2},
		{"park next despite again", navStopAfter, 2, 0, RepeatOff, false, true, 1},
		{"park wrapped queue", navStopAfter, 3, 2, RepeatOff, false, false, 0},
		{"park current with repeat one", navStopAfter, 2, 0, RepeatOne, false, true, navPause},
		{"park radio end", navStopAfter, 2, 1, RepeatAll, true, true, navPause},
		{"empty finish", navEnded, 0, -1, RepeatOff, false, false, navPause},
		{"empty loop", navEnded, 0, -1, RepeatAll, false, false, navIdle},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &Player{at: tc.at, order: make([]int, tc.count), repeat: tc.repeat}
			if tc.feed {
				p.feed = func(func([]netease.Track)) {}
			}
			native := lib.navigate(uint8(tc.event), tc.at, tc.count, int(tc.repeat), tc.feed, tc.again)
			fallback := p.navigationGo(tc.event, tc.again)
			if native != tc.want || fallback != tc.want {
				t.Fatalf("native %d, Go %d, want %d", native, fallback, tc.want)
			}
		})
	}
}

// Stop-after runs its notification first, a replay is consumed once, and radio skips cancel only explicit loads.
func TestRustNavigationPlayback(t *testing.T) {
	lib := useTestRustQueue(t)
	if lib.navigate == nil {
		t.Fatal("navigation symbol is missing")
	}
	var calls []navigationEvent
	counted := *lib
	counted.navigate = func(event uint8, at, count, repeat int, feed, again bool) int {
		calls = append(calls, navigationEvent(event))
		return lib.navigate(event, at, count, repeat, feed, again)
	}
	nativeQueue.Store(&counted)
	p, ch := gaplessPlayer(t)
	p.SetAgain(true)
	// Reading the upcoming track and checking whether to preload it are
	// repeated queries between events and should never call the planner.
	if p.NextIndex() != 1 {
		t.Fatal("missing upcoming row")
	}
	p.nearEnd(time.Second)
	var stopped, heard int
	p.Listened = func(_ netease.Track, _ time.Duration, ended bool) {
		if ended {
			heard++
		}
	}
	p.SongStopped = func() {
		stopped++
		if p.StopAfterSong || heard != 1 {
			t.Fatal("stop notification arrived before recording the end")
		}
		p.repeat = RepeatOne
	}
	p.StopAfterSong = true
	p.ended()
	if stopped != 1 || p.Playing() || p.at != 0 || !p.Again() {
		t.Fatal("stop-after lost precedence or ignored the callback's new repeat mode")
	}
	p.repeat = RepeatOff
	p.playing = true
	p.ended()
	if p.at != 0 || !p.Playing() || p.Again() {
		t.Fatal("replay should play this track once more")
	}
	p.ended()
	finishNavigation(t, p, ch)
	if p.Current().ID != 2 || heard != 2 {
		t.Fatalf("natural advance: track %d, ended listens %d", p.Current().ID, heard)
	}
	p.Prev()
	finishNavigation(t, p, ch)
	if p.Current().ID != 1 {
		t.Fatal("previous did not load track one")
	}
	p.Next()
	finishNavigation(t, p, ch)
	if p.Current().ID != 2 {
		t.Fatal("next did not load track two")
	}
	p.feed = func(func([]netease.Track)) {}
	gen := p.gen
	p.ended()
	if !p.awaiting || p.gen != gen || p.out == nil {
		t.Fatal("a naturally finished radio should wait with its load intact")
	}
	p.Next()
	if !p.awaiting || p.gen == gen || p.out != nil {
		t.Fatal("manual radio skip did not invalidate the old load")
	}
	want := []navigationEvent{navStopAfter, navEnded, navEnded, navPrevious, navNext, navEnded, navNext}
	if !slices.Equal(calls, want) {
		t.Fatalf("native calls %v, want %v", calls, want)
	}
}

// Older libraries and an out-of-range native result fall back before loading another row.
func TestNavigationPlannerFallback(t *testing.T) {
	old := nativeQueue.Swap(nil)
	t.Cleanup(func() { nativeQueue.Store(old) })
	p := queued(1, 4, 5)
	for _, lib := range []*queueLibrary{nil, {}, {navigate: func(uint8, int, int, int, bool, bool) int { return 200 }}} {
		nativeQueue.Store(lib)
		if at := p.navigation(navNext); at != 0 {
			t.Fatalf("next row %d, want 0", at)
		}
		if at := p.navigation(navEnded); at != navPause {
			t.Fatalf("ended action %d, want pause", at)
		}
	}
}

// A bad no-row action must never wait, stop or restart with a playable next row.
func TestNavigationRejectsPrematureActions(t *testing.T) {
	old := nativeQueue.Swap(nil)
	t.Cleanup(func() { nativeQueue.Store(old) })
	for _, tc := range []struct {
		name        string
		result      int
		event       navigationEvent
		wantPlaying bool
	}{
		{"manual radio wait", navWait, navNext, true},
		{"natural radio wait", navWait, navEnded, true},
		{"natural pause", navPause, navEnded, true},
		{"park current instead of next", navPause, navStopAfter, false},
		{"unrequested replay", navReplay, navEnded, true},
		{"ignore nonempty queue", navIdle, navNext, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, ch := gaplessPlayer(t)
			calls := 0
			nativeQueue.Store(&queueLibrary{navigate: func(uint8, int, int, int, bool, bool) int {
				calls++
				return tc.result
			}})
			p.feed = func(func([]netease.Track)) {}
			if tc.event == navNext {
				p.Next()
			} else {
				p.StopAfterSong = tc.event == navStopAfter
				p.ended()
			}
			if calls != 1 || p.at != 1 || p.awaiting {
				t.Fatalf("native calls %d, row %d, waiting %v", calls, p.at, p.awaiting)
			}
			finishNavigation(t, p, ch)
			if p.Current().ID != 2 || p.Playing() != tc.wantPlaying {
				t.Fatalf("track %d, playing %v", p.Current().ID, p.Playing())
			}
		})
	}
}
