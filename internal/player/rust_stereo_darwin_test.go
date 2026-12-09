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

func checkStereoAnalysis(t *testing.T, got, want Analysis) {
	t.Helper()
	for b := range AnBands {
		if got.L[b] != want.L[b] || got.R[b] != want.R[b] {
			t.Fatalf("band %d L/R = %v/%v, want %v/%v", b, got.L[b], got.R[b], want.L[b], want.R[b])
		}
	}
	for _, m := range []struct {
		name      string
		got, want float32
	}{
		{"RMS L", got.RmsL, want.RmsL}, {"RMS R", got.RmsR, want.RmsR}, {"peak", got.Peak, want.Peak},
		{"correlation", got.Corr, want.Corr}, {"low", got.Low, want.Low},
	} {
		if m.got == m.want || math.IsNaN(float64(m.got)) && math.IsNaN(float64(m.want)) {
			continue
		}
		if !(math.Abs(float64(m.got)-float64(m.want)) <= 1e-6) {
			t.Fatalf("%s = %g, want %g", m.name, m.got, m.want)
		}
	}
}

// Each channel retains its own quantized spectrum, including mono, antiphase,
// quiet signals and noise, and the meters match the Go calculation.
func TestRustStereoAnalysis(t *testing.T) {
	useTestRustAudio(t)
	native := nativeStereo.Load()
	var zero, bass, treble, opposite, noiseL, noiseR, quiet, impulse [fftSize]float32
	rng := rand.New(rand.NewPCG(1774, 1885))
	for i := range bass {
		phase := 2 * math.Pi * float64(i) / fftSize
		bass[i] = float32(.6 * math.Sin(3*phase))
		treble[i] = float32(.14 * math.Cos(131*phase))
		opposite[i] = -bass[i]
		quiet[i] = bass[i] * 1e-7
		noiseL[i], noiseR[i] = .5-rng.Float32(), .5-rng.Float32()
	}
	impulse[fftSize/2] = -1
	for _, rate := range []int{1, 8000, 44100, 48000, 192000, maxPCMRate} {
		for _, tc := range []struct {
			name string
			l, r *[fftSize]float32
		}{
			{"silence", &zero, &zero}, {"left", &bass, &zero}, {"right", &zero, &treble},
			{"stereo", &bass, &treble}, {"mono", &bass, &bass}, {"antiphase", &bass, &opposite},
			{"noise", &noiseL, &noiseR}, {"quiet", &quiet, &quiet}, {"impulse", &zero, &impulse},
		} {
			t.Run(fmt.Sprintf("%d/%s", rate, tc.name), func(t *testing.T) {
				s := newSpectrum(rate, 0)
				an, ref := newAnalyzer(rate), newAnalyzer(rate)
				l, r := tc.l[:], tc.r[:]
				if !an.measureStereoNative(l, r, &s.window) {
					t.Fatal("native stereo analysis rejected a finite window")
				}
				nativeStereo.Store(0)
				ref.analyze(0, l, r, &s.window)
				nativeStereo.Store(native)
				an.analyze(0, l, r, &s.window)
				got, ok := an.at(0)
				want, refOK := ref.at(0)
				if !ok || !refOK {
					t.Fatal("missing analysis at chunk 0")
				}
				checkStereoAnalysis(t, got, want)
			})
		}
	}
}

// A malformed float sample takes the fallback and the next clean chunk
// recovers its own stereo spectrum and meters.
func TestRustStereoNonfinite(t *testing.T) {
	useTestRustAudio(t)
	native := nativeStereo.Load()
	s := newSpectrum(44100, 0)
	an, ref := newAnalyzer(s.rate), newAnalyzer(s.rate)
	var l, r [fftSize]float32
	l[fftSize/2], r[fftSize/2] = .5, .2
	for i, v := range []float32{float32(math.NaN()), float32(math.Inf(1)), float32(math.Inf(-1)), 0} {
		r[27] = v
		if i < 3 && an.measureStereoNative(l[:], r[:], &s.window) {
			t.Fatal("native analysis accepted a nonfinite sample")
		}
		nativeStereo.Store(0)
		ref.analyze(int64(i), l[:], r[:], &s.window)
		nativeStereo.Store(native)
		an.analyze(int64(i), l[:], r[:], &s.window)
		want, _ := ref.at(int64(i))
		got, ok := an.at(int64(i))
		if !ok {
			t.Fatal("no analysis for chunk", i)
		}
		checkStereoAnalysis(t, got, want)
	}
}

// Opening analysis mid-window waits for a full stereo chunk, and closing it
// stops recording new chunks while the normal decoder keeps playing.
func TestRustStereoOnDemand(t *testing.T) {
	useTestRustAudio(t)
	fn := nativeStereo.Load()
	if fn == 0 {
		t.Fatal("missing bundled stereo symbol")
	}
	const rate = 48000
	s := openWAVFile(t, wavFile(2, 16, false, false, rate)).(*wavStream)
	var calls int
	probe := purego.NewCallback(func(l, r, window *float32, edges *int, low uintptr, levels *stereoLevels) uint32 {
		if an := s.spec.analyzer(); an != nil && edges == &an.edges[0] {
			calls++
		}
		status, _, _ := purego.SyscallN(fn, uintptr(unsafe.Pointer(l)), uintptr(unsafe.Pointer(r)), uintptr(unsafe.Pointer(window)), uintptr(unsafe.Pointer(edges)), low, uintptr(unsafe.Pointer(levels)))
		return uint32(status)
	})
	nativeStereo.Store(probe)
	t.Cleanup(func() { nativeStereo.Store(fn) })
	previous := analyzing.Swap(false)
	t.Cleanup(func() { SetAnalyzing(previous) })
	out := audio.NewPlayer(silence{})
	defer out.Close()
	p := Player{stream: s, out: out, playing: true, seeking: true}
	buf := make([]float32, 2*fftSize)
	read := func(frames int) {
		t.Helper()
		if n, err := s.Read(buf[:2*frames]); n != 2*frames || err != nil {
			t.Fatalf("read %d frames: %d, %v", frames, n, err)
		}
	}
	chunk := func(i int) (Analysis, bool) {
		p.seekTo = time.Second * time.Duration(i*fftSize+fftSize/2) / rate
		return p.Analysis()
	}
	read(fftSize / 2)
	if s.spec.analyzer() != nil || calls != 0 {
		t.Fatal("analyzer opened while disabled")
	}
	SetAnalyzing(true)
	read(fftSize / 2)
	if _, ok := chunk(0); ok || calls != 0 {
		t.Fatal("published the partial first window")
	}
	read(fftSize - 1)
	if _, ok := chunk(1); ok || calls != 0 {
		t.Fatal("published before the last stereo frame")
	}
	read(1)
	got, ok := chunk(1)
	if calls != 1 || !ok || got.Corr < .999 || got.RmsL < .34 || got.RmsL > .37 || got.RmsL != got.RmsR || math.Abs(float64(got.Peak)-.5) > .001 {
		t.Fatalf("wrong analysis for a 0.5-amplitude mono tone: %+v, ready=%t", got, ok)
	}
	SetAnalyzing(false)
	read(fftSize)
	if _, ok := chunk(2); ok || calls != 1 {
		t.Fatal("measured a window while closed")
	}
	SetAnalyzing(true)
	read(fftSize)
	if got, ok = chunk(3); calls != 2 || !ok || got.Corr < .999 {
		t.Fatal("no stereo measurement after reopening")
	}
}
