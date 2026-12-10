package player

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"math/rand/v2"
	"sync/atomic"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Matching keeps the same splice when windows reach past the cache, when scores tie or when a sample is nonfinite.
func TestRustStretchMatchEdges(t *testing.T) {
	useTestRustAudio(t)
	const start = 1<<34 + 3 // A seek beyond 32-bit frame positions.
	rng := rand.New(rand.NewPCG(47, 903))
	s := stretch{inStart: start, in: make([]float32, 2*1041+1)}
	for i := range s.in {
		s.in[i] = rng.Float32()*2 - 1
	}
	check := func(nominal, natural int64) int64 {
		t.Helper()
		got, ok := s.matchOffsetNative(start+nominal, start+natural)
		want := s.matchOffsetGo(start+nominal, start+natural)
		if !ok || got != want {
			t.Fatalf("nominal %d, natural %d: Rust offset %d, accepted %t, Go offset %d", nominal, natural, got, ok, want)
		}
		return want
	}
	check(333, 290)
	check(21, -17)   // The reference starts before the cache.
	check(700, 811)  // The last frame has only a left sample.
	check(990, 1200) // The reference lies entirely past EOF.
	// At the signed index limit the native library declines the block.
	if got, want := s.matchOffset(start+333, math.MaxInt64), s.matchOffsetGo(start+333, math.MaxInt64); got != want {
		t.Fatalf("reference past index limit: got offset %d, want %d", got, want)
	}
	s.in[520] = float32(math.NaN())
	check(340, 640) // Only some candidate windows encounter the NaN.
	check(360, 250) // Every score encounters a NaN in the reference.
	clear(s.in)
	if got := check(31, 400); got != -31 {
		t.Fatalf("silence: first available offset is -31, got %d", got)
	}
	for i := 0; i+1 < len(s.in); i += 2 {
		s.in[i], s.in[i+1] = float32(i/2%5), 0.5
	}
	if got := check(378, 221); got != -157 {
		t.Fatalf("periodic tie: first in-phase offset is -157, got %d", got)
	}
}

// Playback of a stereo WAV keeps every sample and the EOF tail through speed changes, seeks and a mixer's glide.
func TestRustStretchPlayback(t *testing.T) {
	useTestRustAudio(t)
	fn := nativeStretchMatch.Load()
	if fn == 0 {
		t.Fatal("missing bundled stretch matcher")
	}
	var target atomic.Pointer[float32]
	var calls atomic.Int64
	probe := purego.NewCallback(func(samples *float32, length, nominal, natural uintptr) uint32 {
		result, _, _ := purego.SyscallN(fn, uintptr(unsafe.Pointer(samples)), length, nominal, natural)
		if samples == target.Load() && int32(result) >= -stretchSeek && int32(result) <= stretchSeek {
			calls.Add(1)
		}
		return uint32(result)
	})
	t.Cleanup(func() {
		target.Store(nil)
		nativeStretchMatch.Store(fn)
	})

	const rate = 16001 // A partial final hop.
	wav := wavFile(2, 16, false, false, rate)
	rng := rand.New(rand.NewPCG(369, 889))
	// Left is a tone; right has distinct transients to distinguish repeated cycles.
	for i := bytes.Index(wav, []byte("data")) + 8 + 2; i < len(wav); i += 4 {
		binary.LittleEndian.PutUint16(wav[i:], uint16(rng.Uint32()))
	}
	for _, tc := range []struct {
		name        string
		speed       float64
		seek, glide bool
	}{
		{"slow", .75, false, false}, {"fast", 1.5, false, false},
		{"double_after_seek", 2, true, false}, {"pass_through", 1, false, false},
		{"glide", 1, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			render := func(symbol uintptr) []float32 {
				s := newStretch(openWAVFile(t, wav), tc.speed)
				// Give this stream a stable cache address while the process-wide probe is installed.
				s.in = make([]float32, 0, 2*rate)
				target.Store(unsafe.SliceData(s.in))
				nativeStretchMatch.Store(symbol)
				buf := make([]float32, 2*701+1)
				if tc.seek {
					if n, err := s.Read(buf); n != len(buf)-1 || err != nil {
						t.Fatalf("before seek: %d samples, %v", n, err)
					}
					if err := s.SetPosition(3817); err != nil {
						t.Fatal(err)
					}
				}
				if tc.glide {
					s.bend(1907, 2011, 1.1)
				}
				var out []float32
				for {
					n, err := s.Read(buf)
					out = append(out, buf[:n]...)
					if err == io.EOF {
						break
					}
					if err != nil || n == 0 || len(out) > 4*rate {
						t.Fatalf("reading WAV: %d samples, %v after %d frames", n, err, len(out)/2)
					}
				}
				return out
			}
			want := render(0)
			calls.Store(0)
			got := render(probe)
			if matched := calls.Load() > 0; matched != (tc.speed != 1 || tc.glide) {
				t.Fatalf("speed %g, glide %t: matcher accepted %d calls", tc.speed, tc.glide, calls.Load())
			}
			if len(got) == 0 || len(got) != len(want) {
				t.Fatalf("got %d frames, want %d", len(got)/2, len(want)/2)
			}
			for i, sample := range want {
				if math.Float32bits(got[i]) != math.Float32bits(sample) {
					t.Fatalf("frame %d, channel %d: got %g, want %g", i/2, i%2, got[i], sample)
				}
			}
		})
	}
}
