//go:build darwin

package player

import (
	"math"
	"testing"
)

// Rust waveform energy preserves mono folding across a decoder block.
func TestRustWaveEnergy(t *testing.T) {
	useTestRustAudio(t)
	samples := make([]float32, 2*1024)
	var want float64
	for i := 0; i < 1024; i++ {
		l := float32(math.Sin(float64(i) * .03))
		r := -l
		samples[2*i] = l
		samples[2*i+1] = r
		m := (l + r) / 2
		want += float64(m * m)
	}
	var e waveEnergy
	e.add(samples, 2)
	if e.sum != want {
		t.Fatalf("sum=%g want %g", e.sum, want)
	}
}
