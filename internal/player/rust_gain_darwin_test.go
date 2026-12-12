//go:build darwin

package player

import (
	"math"
	"testing"
)

// The Rust equal-power gain block matches both standard fade directions.
func TestRustGainMatchesGo(t *testing.T) {
	useTestRustAudio(t)
	for _, tc := range []struct {
		mode int
		f    func(float64) float64
	}{{1, powerOut}, {2, powerIn}} {
		samples := make([]float32, 2048)
		want := make([]float32, len(samples))
		for i := 0; i < len(samples); i++ {
			samples[i] = float32(0.4 + float64(i%17)/100)
			want[i] = samples[i]
		}
		const from int64 = 37
		const length int64 = 701
		for i := 0; i < len(want)/2; i++ {
			u := math.Min(math.Max(float64(i)/float64(length), 0), 1)
			g := float32(tc.f(u))
			want[2*i] *= g
			want[2*i+1] *= g
		}
		if !nativeGainBlock(samples, from, length, 37, tc.mode) {
			t.Fatal("Rust gain symbol unavailable")
		}
		for i := range samples {
			if d := math.Abs(float64(samples[i] - want[i])); d > 2e-6 {
				t.Fatalf("mode %d sample %d differs %g", tc.mode, i, d)
			}
		}
	}
}
