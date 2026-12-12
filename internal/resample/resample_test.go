package resample

import (
	"math"
	"testing"
)

func tone(rate, n int) []float32 {
	out := make([]float32, 2*n)
	for i := 0; i < n; i++ {
		v := float32(.5 * math.Sin(2*math.Pi*440*float64(i)/float64(rate)))
		out[2*i] = v
		out[2*i+1] = v
	}
	return out
}

// Chunk boundaries do not change the filtered output.
func TestPushChunksMatchesWhole(t *testing.T) {
	in := tone(44100, 22050)
	whole := New(44100, 2, 16000).Push(nil, in)
	r := New(44100, 2, 16000)
	var got []float32
	for i := 0; i < len(in); i += 2002 {
		j := min(i+2002, len(in))
		got = r.Push(got, in[i:j])
	}
	if len(got) != len(whole) {
		t.Fatalf("got %d samples, want %d", len(got), len(whole))
	}
	for i := range whole {
		if d := math.Abs(float64(got[i] - whole[i])); d > 1e-6 {
			t.Fatalf("sample %d differs %g", i, d)
		}
	}
}
