package player

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"netease-music-mygo/internal/netease"
)

// Switching modes shuffles the supplied order in one call and preserves the current song and playback position.
func TestRustShuffleMode(t *testing.T) {
	loaded := useTestRustQueue(t)
	if loaded.shuffle == nil {
		t.Fatal("missing Rust shuffle")
	}
	lib := *loaded
	calls := 0
	lib.shuffle = func(order *int, count uintptr, first int, seed uint64) uint8 {
		calls++
		return loaded.shuffle(order, count, first, seed)
	}
	nativeQueue.Store(&lib)
	// Start in a listener-edited order with two catalog entries for the same song.
	tracks := make([]netease.Track, 1024)
	for i := range tracks {
		tracks[i].ID = int64(i / 2)
	}
	p := &Player{}
	p.Cue(tracks)
	slices.Reverse(p.order)
	p.at = 154
	first := p.order[p.at]
	p.track = &p.queue[first]
	p.Hold(42 * time.Second)
	p.SetMode(ModeShuffle)
	if calls != 1 || p.Mode() != ModeShuffle || p.at != 0 || p.order[0] != first || p.track != &p.queue[first] || p.Position() != 42*time.Second {
		t.Fatalf("shuffle: calls %d, mode %v, at %d, first %d", calls, p.Mode(), p.at, p.order[0])
	}
	got := slices.Clone(p.order)
	slices.Sort(got)
	for i, entry := range got {
		if i != entry {
			t.Fatalf("lost catalog entry %d", i)
		}
	}
	p.SetMode(ModeOrder)
	if calls != 1 || p.at != first || !slices.Equal(p.order, got) {
		t.Fatalf("ordered playback: calls %d, at %d", calls, p.at)
	}
	// Older dylibs leave the optional function nil; the same operation still works.
	lib.shuffle = nil
	p.SetMode(ModeShuffle)
	if p.at != 0 || p.order[0] != first {
		t.Fatalf("old dylib fallback: at %d, first %d", p.at, p.order[0])
	}
}

// Benchmark shuffling the full play order, with the seed and the Go/Rust call included.
func BenchmarkQueueShuffle(b *testing.B) {
	useTestRustQueue(b)
	for _, n := range []int{8, 32, 64, 128, 512, 4096} {
		order := make([]int, n)
		for i := range order {
			order[i] = i
		}
		b.Run(strconv.Itoa(n)+"/Go", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				shuffleOrderGo(order, n/2)
			}
		})
		b.Run(strconv.Itoa(n)+"/Rust", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if !nativeShuffle(order, n/2) {
					b.Fatal("native shuffle failed")
				}
			}
		})
	}
}
