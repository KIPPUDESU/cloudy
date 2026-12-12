//go:build !darwin

package resample

func register(uintptr)                                             {}
func nativeRun([]float32, []float32, float64, int64, *float64) int { return -1 }
