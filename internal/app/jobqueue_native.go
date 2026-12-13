package app

const (
	nativeJobAdd = iota + 1
	nativeJobNext
	nativeJobFail
	nativeJobRetry
	nativeJobRemove
	nativeJobClear
	nativeJobDrop
)

// nativeJobPlan contains the key-only result of a Rust queue transition.
// Payloads, failure reasons, and cancellation remain in Go.
type nativeJobPlan struct {
	running string
	waiting []string
	failed  []string
	status  int
	count   int
}
