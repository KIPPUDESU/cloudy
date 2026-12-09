package player

import (
	"math"
	"testing"
)

// Benchmark the visualizer's 1024-frame FFT and all 24 bands on one audio window.
func BenchmarkSpectrumBands(b *testing.B) {
	useTestRustAudio(b)
	s := newSpectrum(48000, 0)
	s.acc = make([]float32, fftSize)
	for i := range s.acc {
		phase := 2 * math.Pi * float64(i) / float64(s.rate)
		s.acc[i] = float32(0.4*math.Sin(110*phase) + 0.12*math.Sin(1997*phase))
	}
	s.measureBandsGo()
	b.Run("Go", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			s.measureBandsGo()
		}
	})
	b.Run("Rust", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if !s.measureBandsNative() {
				b.Fatal("native FFT rejected the audio window")
			}
		}
	})
}
