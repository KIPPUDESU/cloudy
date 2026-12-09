package player

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo/audio"
)

func checkSpectrumBands(t *testing.T, got, want [Bands]float32) {
	t.Helper()
	for b, w := range want {
		g := got[b]
		if g == w || math.IsNaN(float64(g)) && math.IsNaN(float64(w)) {
			continue
		}
		if !(g >= 0 && g <= 1 && math.Abs(float64(g)-float64(w)) <= 1e-6) {
			t.Fatalf("band %d: got %g, want %g", b, g, w)
		}
	}
}

// Tones, transients, silence and broadband noise retain their band levels at
// every supported rate, including rates whose band edges extend past Nyquist.
func TestRustSpectrumBands(t *testing.T) {
	useTestRustAudio(t)
	var silence, impulse, tone, quiet, noise [fftSize]float32
	rng := rand.New(rand.NewPCG(173, 960))
	impulse[fftSize/2] = 1
	for i := range tone {
		phase := 2 * math.Pi * float64(i) / fftSize
		tone[i] = float32(.05*math.Sin(51*phase) + .013*math.Cos(117*phase))
		quiet[i] = tone[i] * .001
		noise[i] = 2*rng.Float32() - 1
	}
	for _, rate := range []int{1, 8000, 44100, 48000, 192000, maxPCMRate} {
		for name, samples := range map[string]*[fftSize]float32{
			"silence": &silence, "impulse": &impulse, "tone": &tone, "quiet": &quiet, "noise": &noise,
		} {
			t.Run(fmt.Sprintf("%d/%s", rate, name), func(t *testing.T) {
				s := newSpectrum(rate, 0)
				s.acc = samples[:]
				s.measureBandsGo()
				want := s.bands
				for i := range s.bands {
					s.bands[i] = -1
				}
				if !s.measureBandsNative() {
					t.Fatal("native spectrum rejected a full finite window")
				}
				checkSpectrumBands(t, s.bands, want)
			})
		}
	}
}

// Nonfinite PCM follows the existing Go spectrum semantics and a later finite
// chunk replaces those levels without contaminating the visualizer.
func TestRustSpectrumNonfinite(t *testing.T) {
	useTestRustAudio(t)
	s := newSpectrum(44100, 0)
	ref := newSpectrum(44100, 0)
	s.acc = make([]float32, fftSize)
	ref.acc = s.acc
	for i, v := range []float32{float32(math.NaN()), float32(math.Inf(1)), float32(math.Inf(-1)), 0} {
		s.acc[fftSize/3] = v
		ref.measureBandsGo()
		s.analyze(int64(i))
		got, ok := s.at(int64(i * fftSize))
		if !ok {
			t.Fatal("no spectrum after decoding the chunk")
		}
		checkSpectrumBands(t, got, ref.bands)
	}
}

// After a seek the visualizer picks up at the first full chunk, returning the
// tone at the playhead even when multiple decoder reads filled that chunk.
func TestRustSpectrumPlaybackSeek(t *testing.T) {
	useTestRustAudio(t)
	fn := nativeSpectrum.Load()
	if fn == 0 {
		t.Fatal("missing bundled spectrum symbol")
	}
	var calls int
	probe := purego.NewCallback(func(mono, window *float32, edges *int, out *float32) uint32 {
		calls++
		status, _, _ := purego.SyscallN(fn, uintptr(unsafe.Pointer(mono)), uintptr(unsafe.Pointer(window)), uintptr(unsafe.Pointer(edges)), uintptr(unsafe.Pointer(out)))
		return uint32(status)
	})
	nativeSpectrum.Store(probe)
	t.Cleanup(func() { nativeSpectrum.Store(fn) })
	const rate = 48000
	s := openWAVFile(t, wavFile(2, 16, false, false, rate)).(*wavStream)
	out := audio.NewPlayer(silence{})
	defer out.Close()
	p := Player{stream: s, out: out, playing: true, seeking: true, seekTo: time.Second * (2*fftSize + fftSize/2) / rate}
	const tail = 17
	if err := s.SetPosition(2*fftSize - tail); err != nil {
		t.Fatal(err)
	}
	buf := make([]float32, (tail+fftSize-1)*2)
	if n, err := s.Read(buf); n != len(buf) || err != nil {
		t.Fatalf("first read returned %d, %v", n, err)
	}
	if _, ok := p.Levels(); ok || calls != 0 {
		t.Fatalf("partial window appeared before the last frame (calls %d)", calls)
	}
	if n, err := s.Read(buf[:2]); n != 2 || err != nil {
		t.Fatalf("last frame returned %d, %v", n, err)
	}
	got, ok := p.Levels()
	if !ok || calls != 1 {
		t.Fatalf("no complete spectrum at the playhead (calls %d)", calls)
	}
	if _, ok := s.spec.at(fftSize); ok {
		t.Fatal("partial pre-seek window was labelled complete")
	}
	bin := 1000 * fftSize / rate
	for band := range Bands {
		if s.spec.edges[band] <= bin && bin < s.spec.edges[band+1] {
			if got[band] < .8 || got[0] > .15 || got[Bands-1] > .15 {
				t.Fatalf("wrong peak for 1 kHz in band %d: %v", band, got)
			}
			return
		}
	}
	t.Fatal("1 kHz outside the measured spectrum")
}
