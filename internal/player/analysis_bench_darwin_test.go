package player

import (
	"math"
	"testing"
)

// Measure a full 1024-frame analysis window, including loudness and pitch updates.
func BenchmarkStereoAnalysis(b *testing.B) {
	useTestRustAudio(b)
	stereo, chroma, weight := nativeStereo.Load(), nativeChroma.Load(), nativeKWeight.Load()
	if stereo == 0 || chroma == 0 || weight == 0 {
		b.Fatal("missing analysis functions in the test audio library")
	}
	const rate = 48000
	s := newSpectrum(rate, 0)
	var left, right [fftSize]float32
	for i := range left {
		t := 2 * math.Pi * float64(i) / rate
		left[i] = float32(.31*math.Sin(233*t) + .06*math.Cos(1581*t))
		right[i] = float32(.16*math.Sin(659*t) - .04*math.Cos(3110*t))
	}
	for _, tc := range []struct {
		name                   string
		stereo, chroma, weight uintptr
	}{
		{"Go", 0, 0, 0},
		{"RustStereo", stereo, 0, 0},
		{"RustStereoChroma", stereo, chroma, 0},
		{"Rust", stereo, chroma, weight},
	} {
		b.Run(tc.name, func(b *testing.B) {
			prevStereo := nativeStereo.Swap(tc.stereo)
			prevChroma := nativeChroma.Swap(tc.chroma)
			prevWeight := nativeKWeight.Swap(tc.weight)
			b.Cleanup(func() {
				nativeStereo.Store(prevStereo)
				nativeChroma.Store(prevChroma)
				nativeKWeight.Store(prevWeight)
			})
			an := newAnalyzer(rate)
			var chunk int64
			for range anKeySize / fftSize {
				an.analyze(chunk, left[:], right[:], &s.window)
				chunk++
			}
			b.ReportAllocs()
			for b.Loop() {
				an.analyze(chunk, left[:], right[:], &s.window)
				chunk++
			}
		})
	}
}
