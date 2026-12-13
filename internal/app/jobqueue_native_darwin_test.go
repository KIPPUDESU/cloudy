//go:build darwin

package app

import (
	"os"
	"testing"
)

func useTestRustJobs(t testing.TB) {
	t.Helper()
	resources := os.Getenv("CLOUDY_TEST_JOBS_RESOURCES")
	if resources == "" {
		t.Skip("set CLOUDY_TEST_JOBS_RESOURCES to the staged or bundled resources")
	}
	previous := nativeJobs.Swap(nil)
	t.Cleanup(func() { nativeJobs.Store(previous) })
	if err := loadNativeJobs(resources); err != nil {
		t.Fatal(err)
	}
	if nativeJobs.Load() == nil {
		t.Fatal("Rust jobs planner was not loaded")
	}
}

// The Rust planner preserves FIFO, failure order, and the running selection.
func TestRustJobQueueTransitions(t *testing.T) {
	useTestRustJobs(t)
	plan, ok := nativeJobQueueApply(nativeJobAdd, "run", []string{"a"}, []string{"bad"}, nil, "bad")
	if !ok || plan.status != 1 || len(plan.failed) != 0 || len(plan.waiting) != 2 || plan.waiting[1] != "bad" {
		t.Fatalf("add plan %+v, ok %t", plan, ok)
	}
	plan, ok = nativeJobQueueApply(nativeJobRetry, "run", []string{"a"}, []string{"b", "c", "d"}, []string{"d", "b"}, "")
	if !ok || plan.count != 2 || len(plan.waiting) != 3 || plan.waiting[1] != "b" || plan.waiting[2] != "d" || len(plan.failed) != 1 || plan.failed[0] != "c" {
		t.Fatalf("retry plan %+v, ok %t", plan, ok)
	}
	plan, ok = nativeJobQueueApply(nativeJobRemove, "run", []string{"a"}, []string{"bad"}, nil, "a")
	if !ok || plan.status != wasWaiting || len(plan.waiting) != 0 {
		t.Fatalf("remove plan %+v, ok %t", plan, ok)
	}

	q := jobQueue[cloudUpload, fileKey]{}
	first := cloudUpload{Path: "/music/first.flac", Title: "甲"}
	second := cloudUpload{Path: "/music/second.flac", Title: "乙"}
	if !q.add(first) || !q.add(second) || q.add(first) {
		t.Fatalf("add state waiting=%+v", q.waiting)
	}
	it, ok := q.next()
	if !ok || it.Path != first.Path || len(q.waiting) != 1 || q.waiting[0].Path != second.Path {
		t.Fatalf("next item=%+v ok=%t waiting=%+v", it, ok, q.waiting)
	}
	q.running = &it
	q.finish()
	q.fail(it, "断网")
	if n := q.retry(); n != 1 || len(q.waiting) != 2 || q.waiting[1].Path != first.Path {
		t.Fatalf("retry n=%d waiting=%+v failed=%+v", n, q.waiting, q.failed)
	}
	if removed, state := q.remove(fileKey{}.key(first)); state != wasWaiting || removed.Path != first.Path {
		t.Fatalf("remove item=%+v state=%d waiting=%+v", removed, state, q.waiting)
	}
}
