package player

import (
	"fmt"
	"math/rand/v2"
	"os"
	"reflect"
	"slices"
	"testing"
	"unsafe"

	"netease-music-mygo/internal/netease"
)

func useTestRustQueue(t testing.TB) *queueLibrary {
	t.Helper()
	resources := os.Getenv("CLOUDY_TEST_QUEUE_RESOURCES")
	if resources == "" {
		t.Skip("set CLOUDY_TEST_QUEUE_RESOURCES to the staged or bundled resources")
	}
	old := nativeQueue.Swap(nil)
	t.Cleanup(func() { nativeQueue.Store(old) })
	if err := LoadNativeQueue(resources); err != nil {
		t.Fatal(err)
	}
	lib := nativeQueue.Load()
	if lib == nil || lib.plan == nil {
		t.Fatal("Rust queue planner was not loaded")
	}
	return lib
}

func queuePlanPlayer(tracks []netease.Track, order []int, at int) *Player {
	p := &Player{queue: slices.Clone(tracks), order: slices.Clone(order), at: at, shuffle: true}
	if at >= 0 {
		current := p.queue[p.order[at]]
		p.track = &current
	}
	return p
}

// Play Next moves the first catalog match with its original metadata.
func TestRustQueuePlayNext(t *testing.T) {
	useTestRustQueue(t)
	catalog := []netease.Track{
		{ID: 7, Name: "first upload", Album: netease.Album{Name: "原版"}},
		{ID: 42, Name: "playing"},
		{ID: 7, Name: "second upload"},
		{ID: -3, Name: "local", LocalPath: "/music/雨.flac"},
		{ID: 88, Name: "podcast", ProgramID: 132},
	}
	added := netease.Track{ID: -12, Name: "new local", LocalPath: "/music/晴.flac", Artists: []netease.Artist{{Name: "晴"}}}
	p := queuePlanPlayer(catalog, []int{3, 0, 1, 4, 2}, 2)
	request := []netease.Track{{ID: 7}, {ID: 7, Name: "duplicate"}, {ID: 42}, {ID: 88}, added, {ID: -12, Name: "later"}, {ID: -3}}
	notified := 0
	p.Changed = func() { notified++ }
	n := p.PlayNext(request)
	if n != 4 || notified != 1 || p.at != 0 || !p.Shuffle() {
		t.Fatalf("placed %d, changes %d, at %d, shuffle %t", n, notified, p.at, p.Shuffle())
	}
	if !slices.Equal(p.order, []int{1, 0, 4, 5, 3, 2}) || !reflect.DeepEqual(p.track, &catalog[1]) || !reflect.DeepEqual(p.queue, append(slices.Clone(catalog), added)) {
		t.Fatalf("order %v, current %+v, catalog %+v", p.order, p.track, p.queue)
	}
	if n := p.PlayNext(nil); n != 0 || notified != 1 {
		t.Fatalf("empty request placed %d, changes %d", n, notified)
	}
	if n := p.PlayNext([]netease.Track{{ID: 42}, {ID: 42}}); n != 0 || notified != 1 {
		t.Fatalf("requesting the current track twice placed %d, changes %d", n, notified)
	}
}

// A playlist sent by the public player goes through the loaded planner once.
func TestRustQueuePlayNextBatch(t *testing.T) {
	lib := useTestRustQueue(t)
	counted := *lib
	calls := 0
	counted.plan = func(ids *int64, queued, requested uintptr, order *int, ordered uintptr, at int, current int64, out *int) uint8 {
		calls++
		return lib.plan(ids, queued, requested, order, ordered, at, current, out)
	}
	nativeQueue.Store(&counted)
	ids := make([]int64, 128)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	request := make([]netease.Track, 64)
	for i := range request {
		request[i].ID = int64(1000 + i)
	}
	request[0].Artists = []netease.Artist{{Name: "artist from request"}}
	request[1] = netease.Track{ID: 128, Name: "replacement metadata"}
	p := queued(63, ids...)
	p.queue[127].Name = "original catalog entry"
	if n := p.PlayNext(request); n != len(request) || calls != 1 || p.at != 63 || p.queue[p.order[64]].ID != 1000 {
		t.Fatalf("playlist edit: %d placed in %d native calls at %d", n, calls, p.at)
	}
	if !reflect.DeepEqual(p.queue[len(ids)], request[0]) || p.queue[127].Name != "original catalog entry" {
		t.Fatal("native plan lost metadata from a new or existing track")
	}
}

// The native edit matches the Go catalog, play order and cursor for shuffled queues and duplicate requests.
func TestRustQueueDifferential(t *testing.T) {
	lib := useTestRustQueue(t)
	check := func(catalog []netease.Track, order []int, at int, request []netease.Track) {
		t.Helper()
		got := queuePlanPlayer(catalog, order, at)
		want := queuePlanPlayer(catalog, order, at)
		g, ok := lib.placeNext(got, request)
		w := want.placeNextGo(request)
		if !ok || g != w || got.at != want.at || !slices.Equal(got.order, want.order) ||
			!reflect.DeepEqual(got.queue, want.queue) || !reflect.DeepEqual(got.track, want.track) {
			t.Fatalf("catalog %+v order %v at %d request %+v: got (%t, %d) %+v %v at %d; want %d %+v %v at %d",
				catalog, order, at, request, ok, g, got.queue, got.order, got.at, w, want.queue, want.order, want.at)
		}
	}
	check(nil, nil, -1, []netease.Track{{ID: 0}, {ID: -12, Name: "first"}, {ID: -12, Name: "second"}})
	check([]netease.Track{{ID: 5}}, []int{0}, -1, []netease.Track{{ID: 0}, {ID: 5}, {ID: 7}})
	// A restored queue can contain a duplicate play-order entry and a
	// catalog-only track; moving one occurrence must preserve the other.
	check([]netease.Track{{ID: 1}, {ID: 2}, {ID: 3}}, []int{0, 1, 0}, 1,
		[]netease.Track{{ID: 1}, {ID: 3}, {ID: 4}})
	random := rand.New(rand.NewPCG(39, 412))
	tracks := func(n int) []netease.Track {
		out := make([]netease.Track, n)
		for i := range out {
			out[i] = netease.Track{ID: int64(random.IntN(20)) - 5, Name: fmt.Sprintf("record %d", random.Uint32())}
		}
		return out
	}
	for i := 0; i < 350; i++ {
		catalog := tracks(random.IntN(32))
		order := random.Perm(len(catalog))
		at := random.IntN(len(catalog)+1) - 1
		check(catalog, order, at, tracks(random.IntN(24)+1))
	}
}

// An unavailable planner and a failed native call both produce the original queue edit.
func TestQueuePlannerFallback(t *testing.T) {
	previous := nativeQueue.Swap(nil)
	t.Cleanup(func() { nativeQueue.Store(previous) })
	if err := LoadNativeQueue(t.TempDir()); err == nil || nativeQueue.Load() != nil {
		t.Fatal("an older app bundle without the queue library should keep the Go planner")
	}
	req := []netease.Track{{ID: 8}, {ID: 3}, {ID: 2}, {ID: 8}}
	want := queued(1, 1, 2, 3, 4)
	w := want.placeNextGo(req)
	// The last order index is out of bounds after a valid addition. No
	// part of the plan should be applied before returning to Go.
	bad := &queueLibrary{plan: func(_ *int64, _, _ uintptr, _ *int, _ uintptr, _ int, _ int64, out *int) uint8 {
		copy(unsafe.Slice(out, 10), []int{2, 1, 1, 5, 0, 0, 1, 4, 2, 99})
		return 1
	}}
	probe := queued(1, 1, 2, 3, 4)
	if _, ok := bad.placeNext(probe, req); ok || len(probe.queue) != 4 || !slices.Equal(probe.order, []int{0, 1, 2, 3}) || probe.at != 1 {
		t.Fatal("applied a partial or invalid native plan")
	}
	for _, planner := range []*queueLibrary{nil, bad} {
		nativeQueue.Store(planner)
		got := queued(1, 1, 2, 3, 4)
		g := got.placeNext(req)
		if g != w || got.at != want.at || !slices.Equal(got.order, want.order) || !reflect.DeepEqual(got.queue, want.queue) {
			t.Fatalf("fallback: placed %d in %v at %d, want %d in %v at %d", g, got.order, got.at, w, want.order, want.at)
		}
	}
}

// Compare single insertions and playlist batches, including marshaling and application of each native plan.
func BenchmarkQueuePlaceNext(b *testing.B) {
	lib := useTestRustQueue(b)
	for _, tc := range []struct {
		name           string
		queue, request int
	}{{"Single", 80, 1}, {"SmallBatch", 80, 3}, {"Playlist", 1000, 300}} {
		catalog := make([]netease.Track, tc.queue)
		order := make([]int, len(catalog))
		for i := range catalog {
			catalog[i].ID = int64(i + 1)
			order[i] = i
		}
		request := make([]netease.Track, tc.request)
		for i := range request {
			id := tc.queue - i
			if i%2 == 0 {
				id = tc.queue + i + 1
			}
			request[i] = netease.Track{ID: int64(id)}
		}
		for _, variant := range []struct {
			name string
			edit func(*Player, []netease.Track) int
		}{
			{"Go", (*Player).placeNextGo},
			{"Rust", func(p *Player, tracks []netease.Track) int {
				n, ok := lib.placeNext(p, tracks)
				if !ok {
					return -1
				}
				return n
			}},
			{"Dispatch", (*Player).placeNext},
		} {
			b.Run(tc.name+"/"+variant.name, func(b *testing.B) {
				p := queuePlanPlayer(catalog, order, len(order)/2)
				p.queue = slices.Grow(p.queue, len(request))
				p.order = slices.Grow(p.order, len(request))
				b.ReportAllocs()
				for b.Loop() {
					p.at = len(order) / 2
					p.queue = p.queue[:len(catalog)]
					p.order = p.order[:len(order)]
					copy(p.order, order)
					if n := variant.edit(p, request); n != len(request) {
						b.Fatalf("placed %d, want %d", n, len(request))
					}
				}
			})
		}
	}
}

// Compare the cost of updating a shuffled play order, including each native call.
func BenchmarkQueueEdit(b *testing.B) {
	useTestRustQueue(b)
	for _, n := range []int{32, 128, 256, 512, 1024, 2048, 4096} {
		random := rand.New(rand.NewPCG(3, 19))
		order := random.Perm(n)
		selected := random.Perm(n)
		p := &Player{queue: make([]netease.Track, n)}
		for _, native := range []bool{false, true} {
			name := "Go"
			if native {
				name = "Rust"
			}
			for _, picked := range []int{1, n / 4} {
				rows := selected[:picked]
				b.Run(fmt.Sprintf("Reorder/%d/%d/%s", n, picked, name), func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						p.at = n / 2
						p.order = order
						if native {
							if !nativeReorder(p, rows, n/4) {
								b.Fatal("planner unavailable")
							}
						} else {
							p.reorderGo(rows, n/4)
						}
					}
				})
			}
			b.Run(fmt.Sprintf("Remove/%d/%s", n, name), func(b *testing.B) {
				scratch := make([]int, n)
				b.ReportAllocs()
				for b.Loop() {
					p.at = n / 2
					copy(scratch, order)
					p.order = scratch
					if native {
						if !nativeRemoveAt(p, n/4) {
							b.Fatal("planner unavailable")
						}
					} else {
						p.removeAtGo(n / 4)
					}
				}
			})
		}
	}
}

// Native edits preserve the Go order for duplicate entries and unsorted selections.
func TestRustQueueRowEdits(t *testing.T) {
	useTestRustQueue(t)
	random := rand.New(rand.NewPCG(843, 189))
	for i := 0; i < 500; i++ {
		n := random.IntN(96)
		order := random.Perm(n)
		catalog := make([]netease.Track, n)
		for k := range catalog {
			catalog[k].ID = int64(k / 2)
		}
		if n > 1 && i%2 == 0 {
			order[n-1] = order[0]
		}
		at := random.IntN(n+1) - 1
		rows := make([]int, random.IntN(n+3))
		for j := range rows {
			rows[j] = random.IntN(n+6) - 3
		}
		to := random.IntN(n+6) - 3
		got := queuePlanPlayer(catalog, order, at)
		want := queuePlanPlayer(catalog, order, at)
		if !nativeReorder(got, rows, to) {
			t.Fatal("missing reorder planner")
		}
		want.reorderGo(rows, to)
		if !slices.Equal(got.order, want.order) || got.at != want.at {
			t.Fatalf("move %v of %v to %d at %d: got %v at %d, want %v at %d", rows, order, to, at, got.order, got.at, want.order, want.at)
		}
		if n == 0 {
			continue
		}
		pos := random.IntN(n)
		if !nativeRemoveAt(got, pos) {
			t.Fatal("missing removal planner")
		}
		want.removeAtGo(pos)
		if !slices.Equal(got.order, want.order) {
			t.Fatalf("remove %d from %v: got %v, want %v", pos, order, got.order, want.order)
		}
	}
}

// Dragging and removing rows through the public player keeps playback and radio notifications intact.
func TestRustQueueRowActions(t *testing.T) {
	lib := useTestRustQueue(t)
	counted := *lib
	var moves, removals int
	counted.move = func(n uintptr, rows *int, count uintptr, to int, out *int) uint8 {
		moves++
		return lib.move(n, rows, count, to, out)
	}
	counted.remove = func(order *int, n, queued uintptr, pos int) uint8 {
		removals++
		return lib.remove(order, n, queued, pos)
	}
	if lib.move == nil || lib.remove == nil {
		t.Fatal("missing Rust edit symbols")
	}
	nativeQueue.Store(&counted)
	const n = 4096
	ids := make([]int64, n)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	p := queued(n-2, ids...)
	p.feed = func(func([]netease.Track)) {}
	p.playing = true
	current := p.track
	changes := 0
	p.Changed = func() { changes++ }
	p.Reorder(nil, 4)
	p.Reorder([]int{n - 1, 0, 0, -5}, n-2)
	if !p.feeding || p.at != n-1 || p.queue[p.order[p.at]].ID != current.ID || moves != 1 || changes != 1 {
		t.Fatalf("after reorder: at=%d calls=%d changes=%d feeding=%v", p.at, moves, changes, p.feeding)
	}
	if p.RemoveAt(-1) || p.RemoveAt(p.at) || p.RemoveAt(n) || !p.RemoveAt(0) {
		t.Fatal("only the valid, nonplaying row should be removed")
	}
	if p.at != n-2 || p.queue[p.order[p.at]].ID != current.ID || p.track != current || !p.playing || len(p.queue) != n-1 || removals != 1 || changes != 2 {
		t.Fatalf("after removal: at=%d calls=%d changes=%d queued=%d playing=%v", p.at, removals, changes, len(p.queue), p.playing)
	}
}

// An older library or a rejected native edit leaves the full Go operation available.
func TestQueueRowEditFallback(t *testing.T) {
	old := nativeQueue.Swap(nil)
	t.Cleanup(func() { nativeQueue.Store(old) })
	const n = 4096
	ids := make([]int64, n)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	rows := []int{42, 12, 42, n + 2}
	want := queued(n/2, ids...)
	want.Reorder(rows, n)
	want.RemoveAt(0)
	bad := &queueLibrary{
		// All-zero rows are in range but the plan loses all other songs.
		move:   func(_ uintptr, _ *int, _ uintptr, _ int, _ *int) uint8 { return 1 },
		remove: func(_ *int, _, _ uintptr, _ int) uint8 { return 0 },
	}
	for _, lib := range []*queueLibrary{{}, bad} {
		nativeQueue.Store(lib)
		got := queued(n/2, ids...)
		got.Reorder(rows, n)
		got.RemoveAt(0)
		if !slices.Equal(got.order, want.order) || got.at != want.at || !reflect.DeepEqual(got.queue, want.queue) {
			t.Fatal("fallback changed the queue differently from Go")
		}
	}
}
