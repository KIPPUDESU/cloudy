package player

import (
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"unsafe"

	"netease-music-mygo/internal/netease"
)

// Appending a batch keeps the first track with each ID and leaves a shuffled queue's current row in place.
func TestRustAppendQueue(t *testing.T) {
	lib := useTestRustQueue(t)
	if lib.appendTracks == nil {
		t.Fatal("missing Rust append planner")
	}
	counted := *lib
	calls := 0
	counted.appendTracks = func(ids *int64, queued, requested uintptr) int {
		calls++
		return lib.appendTracks(ids, queued, requested)
	}
	random := rand.New(rand.NewPCG(191, 37))
	for _, n := range []int{1, 32, 256, 2048} {
		catalog := make([]netease.Track, n)
		request := make([]netease.Track, 2*n+5)
		for i := range catalog {
			catalog[i] = netease.Track{ID: int64(i/2 + 1), Name: "existing"}
		}
		for i := range request {
			request[i] = netease.Track{ID: int64(random.IntN(n)) - int64(n/2), Duration: int64(i + 1)}
		}
		request[0] = netease.Track{ID: math.MinInt64, Name: "local", LocalPath: "/music/雪.flac", Artists: []netease.Artist{{Name: "first"}}}
		request[1] = netease.Track{ID: 0, Name: "zero"}
		request[2] = netease.Track{ID: math.MaxInt64, ProgramID: 301}
		request[3] = netease.Track{ID: math.MinInt64, Name: "later metadata"}
		order := random.Perm(n)
		want := queuePlanPlayer(catalog, order, n/2)
		want.appendTracksGo(request)
		nativeQueue.Store(&counted)
		p := queuePlanPlayer(catalog, order, n/2)
		current := p.Current()
		changes := 0
		p.Changed = func() { changes++ }
		got := p.AddToQueue(request)
		if got != len(want.queue)-n || !reflect.DeepEqual(p.Queue(), want.Queue()) || !slices.Equal(p.order, want.order) ||
			p.at != n/2 || p.Current() != current || !p.Shuffle() || changes != 1 {
			t.Fatalf("%d queued: appended %d, at %d, changes %d", n, got, p.at, changes)
		}
		if got := p.AddToQueue(request); got != 0 || changes != 1 {
			t.Fatalf("same batch appended %d again, changes %d", got, changes)
		}
	}
	if calls == 0 {
		t.Fatal("the public queue never used the Rust append planner")
	}
}

// When there is no current song, the first accepted track starts at its appended position in the order.
func TestQueueAppendStartsPlaying(t *testing.T) {
	useTestRustQueue(t)
	p, ch := navigationPlayer(t, []netease.Track{{ID: 1}})
	p.track = nil
	request := make([]netease.Track, 256)
	for i := range request {
		request[i].ID = 1
	}
	request[1] = netease.Track{ID: -2, Name: "first new song", LocalPath: "testdata/seek.mp3"}
	request[2] = netease.Track{ID: -2, Name: "duplicate"}
	if n := p.AddToQueue(request); n != 1 {
		t.Fatalf("added %d", n)
	}
	finishNavigation(t, p, ch)
	if p.at != 1 || !p.Ready() || !p.Playing() || p.Current().Name != "first new song" {
		t.Fatalf("at %d, playing=%v, current=%+v, err=%s", p.at, p.Playing(), p.Current(), p.Err())
	}
}

// A radio keeps the playing track, waits once at the tail, and resumes only if its feed has a new song.
func TestQueueAppendRadio(t *testing.T) {
	useTestRustQueue(t)
	for _, fresh := range []bool{false, true} {
		p, ch := navigationPlayer(t, []netease.Track{{ID: 1, Name: "playing"}, {ID: 2}})
		current := p.Current()
		p.playing = true
		var reply func([]netease.Track)
		calls := 0
		seed := make([]netease.Track, 256)
		for i := range seed {
			seed[i] = *current
		}
		p.RadioFrom("radio", seed, func(got func([]netease.Track)) { calls++; reply = got })
		if p.Current() != current || !p.Playing() || len(p.queue) != 1 || calls != 1 || reply == nil {
			t.Fatalf("radio seed: %d queued, %d requests", len(p.queue), calls)
		}
		p.ended()
		if !p.awaiting || calls != 1 {
			t.Fatal("failed to wait for the outstanding feed")
		}
		more := slices.Clone(seed)
		if fresh {
			more[1] = netease.Track{ID: -30, Name: "from feed", LocalPath: "testdata/seek.mp3"}
			more[2] = netease.Track{ID: -30, Name: "duplicate"}
			more[3] = netease.Track{ID: -40}
			more[4] = netease.Track{ID: -50}
		}
		reply(more)
		if p.awaiting || p.feeding || calls != 1 {
			t.Fatalf("awaiting=%t feeding=%t requests=%d", p.awaiting, p.feeding, calls)
		}
		if fresh {
			finishNavigation(t, p, ch)
			if !slices.Equal(playOrder(p), []int64{1, -30, -40, -50}) || p.at != 1 || !p.Playing() || !p.Ready() || p.Current().Name != "from feed" {
				t.Fatalf("resuming: order %v at %d, err %s", playOrder(p), p.at, p.Err())
			}
		} else if p.Playing() || p.Err() == "" || len(p.queue) != 1 || p.at != 0 || p.Current() != current {
			t.Fatalf("empty feed did not stop at current: %v", p.Current())
		}
	}
}

// Rejecting an incomplete or unordered plan leaves the player untouched before Go appends the full request.
func TestQueueAppendFallback(t *testing.T) {
	previous := nativeQueue.Swap(nil)
	t.Cleanup(func() { nativeQueue.Store(previous) })
	request := make([]netease.Track, 2048)
	for i := range request {
		request[i] = netease.Track{ID: int64(i + 20)}
	}
	want := queued(0, 1)
	want.appendTracksGo(request)
	for _, result := range []int{-1, len(request) + 1, 2, 3} {
		bad := &queueLibrary{appendTracks: func(ids *int64, q, n uintptr) int {
			plan := unsafe.Slice(ids, q+n)[q:]
			plan[0], plan[1], plan[2] = 4, int64(n), 2
			if result == 3 {
				plan[1] = 5
			}
			return result
		}}
		nativeQueue.Store(bad)
		p := queued(0, 1)
		if nativeAppendTracks(p, request) || len(p.queue) != 1 || !slices.Equal(p.order, []int{0}) {
			t.Fatalf("applied part of a rejected plan, result %d", result)
		}
		p.AddToQueue(request)
		if !reflect.DeepEqual(p.queue, want.queue) || !slices.Equal(p.order, want.order) || p.at != 0 {
			t.Fatalf("fallback lost queue entries, result %d", result)
		}
	}
}

// A request can share the catalog's spare capacity, so later inputs may reflect earlier appends.
func TestRustQueueAppendOverlappingInput(t *testing.T) {
	useTestRustQueue(t)
	run := func(appendTo func(*Player, []netease.Track)) []netease.Track {
		backing := make([]netease.Track, 1024)
		for i := range backing {
			backing[i].ID = int64(i)
		}
		p := &Player{queue: backing[128:256]}
		appendTo(p, backing[:512])
		return p.queue
	}
	got := run((*Player).appendTracks)
	want := run((*Player).appendTracksGo)
	if len(want) != 384 || !reflect.DeepEqual(got, want) {
		t.Fatalf("overlapping catalog/input: got %d entries, want %d", len(got), len(want))
	}
}
