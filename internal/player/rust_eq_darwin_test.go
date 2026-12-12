//go:build darwin

package player

import (
	"math"
	"testing"
)

// The Rust biquad block preserves the Go filter recurrence and both channels' state.
func TestRustBiquadMatchesGo(t *testing.T) {
	useTestRustAudio(t)
	s := &shaper{}
	s.filters[0] = bell(48000, 1000, 6, 1.41)
	s.filters[1] = lowShelf(48000, 100, 3)
	s.filters[2] = highShelf(48000, 6000, -4)
	samples := make([]float32, 2048)
	for i := range samples {
		samples[i] = float32(.4 * math.Sin(2*math.Pi*440*float64(i/2)/48000))
	}
	want := append([]float32(nil), samples...)
	var states [nFilters][2]biquadState
	for i := 0; i+1 < len(want); i += 2 {
		l, r := float64(want[i]), float64(want[i+1])
		for k := range s.filters {
			f := &s.filters[k]
			if *f == flat {
				continue
			}
			l = f.run(&states[k][0], l)
			r = f.run(&states[k][1], r)
		}
		want[i], want[i+1] = float32(l), float32(r)
	}
	if !s.nativeFilterBlock(samples) {
		t.Fatal("Rust biquad symbol unavailable")
	}
	for i := range samples {
		if d := math.Abs(float64(samples[i] - want[i])); d > 2e-6 {
			t.Fatalf("sample %d differs by %g", i, d)
		}
	}
}
