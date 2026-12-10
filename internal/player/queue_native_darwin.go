package player

import (
	"math"
	"slices"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
	"netease-music-mygo/internal/native"
	"netease-music-mygo/internal/netease"
)

type nativeQueuePlan func(ids *int64, queued, requested uintptr, order *int, ordered uintptr, at int, current int64, out *int) uint8

type queueLibrary struct {
	transport    func(command, state uint8) uint8
	appendTracks func(ids *int64, queued, requested uintptr) int
	shuffle      func(order *int, count uintptr, first int, seed uint64) uint8
	navigate     func(event uint8, at, count, repeat int, feed, again bool) int
	validOrder   func(order *int, count uintptr) uint8
	plan         nativeQueuePlan
	remove       func(order *int, ordered, queued uintptr, pos int) uint8
	move         func(ordered uintptr, rows *int, count uintptr, to int, out *int) uint8
}

var nativeQueue atomic.Pointer[queueLibrary]

// LoadNativeQueue makes the bundled Rust planner available to queue edits.
func LoadNativeQueue(resources string) error {
	h, err := native.OpenLibrary(resources, "libcloudy_queue.dylib")
	if err != nil {
		return err
	}
	sym, err := purego.Dlsym(h, "cloudy_queue_place_next_v1")
	if err != nil {
		purego.Dlclose(h)
		return err
	}
	lib := new(queueLibrary)
	purego.RegisterFunc(&lib.plan, sym)
	// Earlier bundles export only the play-next planner.
	registerOptional := func(name string, fn any) {
		if sym, err := purego.Dlsym(h, name); err == nil {
			purego.RegisterFunc(fn, sym)
		}
	}
	registerOptional("cloudy_queue_append_v1", &lib.appendTracks)
	registerOptional("cloudy_queue_transport_v1", &lib.transport)
	registerOptional("cloudy_queue_remove_v1", &lib.remove)
	registerOptional("cloudy_queue_reorder_v1", &lib.move)
	registerOptional("cloudy_queue_valid_order_v1", &lib.validOrder)
	registerOptional("cloudy_queue_shuffle_v1", &lib.shuffle)
	registerOptional("cloudy_queue_navigate_v1", &lib.navigate)
	nativeQueue.Store(lib)
	return nil
}

func nativePlaceNext(p *Player, tracks []netease.Track) (int, bool) {
	if lib := nativeQueue.Load(); lib != nil {
		return lib.placeNext(p, tracks)
	}
	return 0, false
}

// Only IDs and indices cross the boundary. The planner writes positions in
// the request for new tracks, followed by the new play order in queue indices.
func (lib *queueLibrary) placeNext(p *Player, tracks []netease.Track) (int, bool) {
	const header = 4
	if lib.plan == nil || len(p.queue) > math.MaxInt-len(tracks) ||
		len(tracks) > (math.MaxInt-header-len(p.order))/2 {
		return 0, false
	}
	cur := int64(0)
	if p.track != nil {
		cur = p.track.ID
	}
	ids := make([]int64, len(p.queue)+len(tracks))
	for i := range p.queue {
		ids[i] = p.queue[i].ID
	}
	for i := range tracks {
		ids[len(p.queue)+i] = tracks[i].ID
	}
	out := make([]int, header+len(p.order)+2*len(tracks))
	if lib.plan(unsafe.SliceData(ids), uintptr(len(p.queue)), uintptr(len(tracks)),
		unsafe.SliceData(p.order), uintptr(len(p.order)), p.at, cur, &out[0]) != 1 {
		return 0, false
	}
	placed, at, nAdded, nOrder := out[0], out[1], out[2], out[3]
	if placed == 0 {
		if at != p.at || nAdded != 0 || nOrder != 0 {
			return 0, false
		}
		for i := range tracks {
			if tracks[i].ID != cur {
				return 0, false
			}
		}
		return 0, true
	}
	if placed < 0 || placed > len(tracks) || nAdded < 0 || nAdded > placed ||
		nOrder < len(p.order)+nAdded || nOrder > len(p.order)+placed ||
		at < -1 || at > p.at || at >= nOrder-placed || p.at-at > len(p.order)+placed-nOrder {
		return 0, false
	}
	added := out[header : header+nAdded]
	order := out[header+nAdded : header+nAdded+nOrder]
	last := -1
	for _, i := range added {
		if i <= last || i >= len(tracks) || tracks[i].ID == cur {
			return 0, false
		}
		last = i
	}
	// The new catalog entries appear once, in order, in the inserted run.
	next := len(p.queue)
	for j, k := range order {
		if k < 0 || k >= len(p.queue)+nAdded {
			return 0, false
		}
		if k >= len(p.queue) {
			if j <= at || j > at+placed || k != next {
				return 0, false
			}
			next++
		}
	}
	if next != len(p.queue)+nAdded {
		return 0, false
	}

	// Apply only after the whole plan has been checked.
	p.queue = slices.Grow(p.queue, nAdded)
	for _, i := range added {
		p.queue = append(p.queue, tracks[i])
	}
	p.order = append(p.order[:0], order...)
	p.at = at
	return placed, true
}

// The Rust removal checks the complete input before changing any index.
// On success it has compacted the existing array, just like slices.Delete.
func nativeRemoveAt(p *Player, pos int) bool {
	lib := nativeQueue.Load()
	if lib == nil || lib.remove == nil || lib.remove(unsafe.SliceData(p.order),
		uintptr(len(p.order)), uintptr(len(p.queue)), pos) != 1 {
		return false
	}
	p.order = p.order[:len(p.order)-1]
	return true
}

func nativeReorder(p *Player, rows []int, to int) bool {
	lib := nativeQueue.Load()
	if lib == nil || lib.move == nil {
		return false
	}
	order := make([]int, len(p.order))
	if lib.move(uintptr(len(order)), unsafe.SliceData(rows), uintptr(len(rows)), to, unsafe.SliceData(order)) != 1 {
		return false
	}
	// The plan is a permutation of rows, even when two rows happen to
	// reference the same catalog entry. Validate before publishing it.
	seen := make([]bool, len(order))
	for i, from := range order {
		if from < 0 || from >= len(order) || seen[from] {
			return false
		}
		seen[from] = true
		order[i] = p.order[from]
	}
	if p.at >= 0 && p.at < len(p.order) && p.order[p.at] >= 0 {
		p.at = slices.Index(order, p.order[p.at])
	}
	p.order = order
	return true
}

func nativeFullOrder(order []int) (valid, handled bool) {
	lib := nativeQueue.Load()
	if lib == nil || lib.validOrder == nil {
		return false, false
	}
	result := lib.validOrder(unsafe.SliceData(order), uintptr(len(order)))
	return result == 1, result <= 1
}

func nativeNavigation(p *Player, event navigationEvent, again bool) (int, bool) {
	lib := nativeQueue.Load()
	if lib == nil || lib.navigate == nil {
		return 0, false
	}
	result := lib.navigate(uint8(event), p.at, len(p.order), int(p.repeat), p.feed != nil, again)
	if result >= 0 {
		return result, result < len(p.order)
	}
	// Waiting can cancel a load, and pausing or replaying affects live
	// audio. Confirm these no-row actions against the current Go state.
	return result, result >= navReplay && result == p.navigationGo(event, again)
}

func nativeTransport(command transportCommand, s transportState) (transportAction, bool) {
	lib := nativeQueue.Load()
	if lib == nil || lib.transport == nil {
		return transportIdle, false
	}
	a := transportAction(lib.transport(uint8(command), uint8(s)))
	if command == transportSeek {
		if s&stateOutput == 0 {
			return a, a == transportPendingSeek
		}
		return a, a == transportSeekNow || a == transportSeekAfterPause
	}
	// A wrong command or an incompatible library cannot dereference a
	// missing device, start the queue on a pause, or cancel a live output.
	switch a {
	case transportIdle:
		return a, true
	case transportResume:
		return a, s&stateOutput != 0 && command != transportPause
	case transportPauseOutput:
		return a, s&stateOutput != 0 && command != transportPlay
	case transportLoad:
		return a, s&(stateOutput|stateLoading|stateQueued) == stateQueued && command != transportPause
	case transportWantPlay:
		return a, s&(stateOutput|stateLoading) == stateLoading && command != transportPause
	case transportWantPause:
		return a, s&stateOutput == 0 && command != transportPlay
	case transportCancelRetry:
		return a, s&(stateOutput|stateLoading|stateRetry) == stateLoading|stateRetry && command != transportPlay
	default:
		return a, false
	}
}
