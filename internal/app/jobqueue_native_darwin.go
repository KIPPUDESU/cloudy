//go:build darwin

package app

import (
	"hash/fnv"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
	"netease-music-mygo/internal/native"
)

type nativeJobsApply func(
	op uint8,
	running uint64,
	waiting *uint64, waitingLen uintptr,
	failed *uint64, failedLen uintptr,
	selected *uint64, selectedLen uintptr,
	target uint64,
	outRunning *uint64,
	outWaiting *uint64, waitingCap uintptr,
	outFailed *uint64, failedCap uintptr,
	outMoved *uint64, movedCap uintptr,
	meta *uintptr,
) uint8

type nativeJobsLibrary struct{ apply nativeJobsApply }

var nativeJobs atomic.Pointer[nativeJobsLibrary]

// loadNativeJobs makes the key-only queue planner available to both app queues.
func loadNativeJobs(resources string) error {
	h, err := native.OpenLibrary(resources, "libcloudy_jobs.dylib")
	if err != nil {
		return err
	}
	sym, err := purego.Dlsym(h, "cloudy_jobs_apply_v1")
	if err != nil {
		purego.Dlclose(h)
		return err
	}
	lib := new(nativeJobsLibrary)
	purego.RegisterFunc(&lib.apply, sym)
	nativeJobs.Store(lib)
	return nil
}

// nativeJobQueueApply hashes keys only for the duration of the call. A hash
// collision falls back to Go, preserving exact string-key semantics.
func nativeJobQueueApply(op uint8, running string, waiting, failed, selected []string, target string) (nativeJobPlan, bool) {
	lib := nativeJobs.Load()
	if lib == nil || lib.apply == nil {
		return nativeJobPlan{}, false
	}
	keys := make(map[uint64]string, 1+len(waiting)+len(failed)+len(selected)+1)
	id := func(key string) (uint64, bool) {
		if key == "" {
			return 0, true
		}
		h := fnv.New64a()
		_, _ = h.Write([]byte(key))
		value := h.Sum64()
		if value == 0 {
			value = 1
		}
		if old, ok := keys[value]; ok && old != key {
			return 0, false
		}
		keys[value] = key
		return value, true
	}
	runningID, ok := id(running)
	if !ok {
		return nativeJobPlan{}, false
	}
	targetID, ok := id(target)
	if !ok {
		return nativeJobPlan{}, false
	}
	toIDs := func(values []string) ([]uint64, bool) {
		ids := make([]uint64, len(values))
		for i, value := range values {
			var ok bool
			ids[i], ok = id(value)
			if !ok {
				return nil, false
			}
		}
		return ids, true
	}
	waitingIDs, ok := toIDs(waiting)
	if !ok {
		return nativeJobPlan{}, false
	}
	failedIDs, ok := toIDs(failed)
	if !ok {
		return nativeJobPlan{}, false
	}
	selectedIDs, ok := toIDs(selected)
	if !ok {
		return nativeJobPlan{}, false
	}
	capWaiting := len(waiting) + len(failed) + len(selected) + 1
	capFailed := len(failed) + 1
	capMoved := len(waiting) + len(failed) + len(selected) + 1
	outWaiting := make([]uint64, capWaiting)
	outFailed := make([]uint64, capFailed)
	outMoved := make([]uint64, capMoved)
	var outRunning uint64
	meta := [4]uintptr{}
	if lib.apply(op, runningID, unsafe.SliceData(waitingIDs), uintptr(len(waitingIDs)),
		unsafe.SliceData(failedIDs), uintptr(len(failedIDs)), unsafe.SliceData(selectedIDs), uintptr(len(selectedIDs)), targetID,
		&outRunning, unsafe.SliceData(outWaiting), uintptr(len(outWaiting)), unsafe.SliceData(outFailed), uintptr(len(outFailed)),
		unsafe.SliceData(outMoved), uintptr(len(outMoved)), &meta[0]) != 1 {
		return nativeJobPlan{}, false
	}
	if meta[1] > uintptr(len(outWaiting)) || meta[2] > uintptr(len(outFailed)) || meta[3] > uintptr(len(outMoved)) {
		return nativeJobPlan{}, false
	}
	keyOf := func(value uint64) (string, bool) {
		if value == 0 {
			return "", true
		}
		key, ok := keys[value]
		return key, ok
	}
	plan := nativeJobPlan{status: int(meta[0]), count: int(meta[3])}
	if plan.running, ok = keyOf(outRunning); !ok {
		return nativeJobPlan{}, false
	}
	plan.waiting = make([]string, meta[1])
	for i, value := range outWaiting[:meta[1]] {
		if plan.waiting[i], ok = keyOf(value); !ok {
			return nativeJobPlan{}, false
		}
	}
	plan.failed = make([]string, meta[2])
	for i, value := range outFailed[:meta[2]] {
		if plan.failed[i], ok = keyOf(value); !ok {
			return nativeJobPlan{}, false
		}
	}
	return plan, true
}
