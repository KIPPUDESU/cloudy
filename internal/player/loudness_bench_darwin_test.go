package player

import (
	"math"
	"testing"
)

// Measure the whole-track loudness calculation in the 8192-frame reads used by the decoder.
func BenchmarkLoudnessScan(b *testing.B) {
	useTestRustAudio(b)
	fn := nativeKWeight.Load()
	if fn == 0 {
		b.Fatal("missing K-weighting in the test audio library")
	}
	const rate = 48000
	samples := make([]float32, 4*rate*2)
	for i := 0; i < len(samples)/2; i++ {
		phase := 2 * math.Pi * float64(i) / rate
		samples[2*i] = float32(.38*math.Sin(97*phase) + .12*math.Sin(739*phase))
		samples[2*i+1] = float32(.27*math.Sin(183*phase) - .09*math.Cos(2711*phase))
	}
	for _, tc := range []struct {
		name string
		fn   uintptr
	}{{"Go", 0}, {"Rust", fn}} {
		b.Run(tc.name, func(b *testing.B) {
			prev := nativeKWeight.Swap(tc.fn)
			b.Cleanup(func() { nativeKWeight.Store(prev) })
			b.ReportAllocs()
			for b.Loop() {
				m := newLoudMeter(rate, 2)
				for at := 0; at < len(samples); at += 8192 * 2 {
					m.feed(samples[at:min(at+8192*2, len(samples))])
				}
				if _, ok := m.integrated(); !ok {
					b.Fatal("tone has no integrated loudness")
				}
			}
		})
	}
}
