//go:build !darwin

package app

func loadNativeJobs(string) error { return nil }

func nativeJobQueueApply(uint8, string, []string, []string, []string, string) (nativeJobPlan, bool) {
	return nativeJobPlan{}, false
}
